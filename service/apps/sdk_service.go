package apps

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/service"
)

// sdkServiceTimeout bounds a single service call made from an app, so a slow
// upstream can't pin a request open indefinitely.
const sdkServiceTimeout = 30 * time.Second

// handleSDKService serves mu.service at /apps/{slug}/sdk/service. It lets an app
// call any registered Mu service by name — weather, places, news, markets and
// the rest — without the SDK having to hardcode a wrapper per service. Register
// a new service and every app can use it immediately.
//
// Security model, mirroring the agent's tool path:
//   - the service set is the live registry, so an app can only reach real,
//     registered capabilities;
//   - account-scoped services (mail, index, images, events) require a signed-in
//     caller, and the account id is bound from the session — an app can never
//     name whose data it wants;
//   - any account_id supplied by the app is discarded before dispatch.
func handleSDKService(w http.ResponseWriter, r *http.Request, slug string) {
	if r.Method != "POST" {
		app.MethodNotAllowed(w, r)
		return
	}
	if !slugRe.MatchString(slug) {
		app.RespondError(w, http.StatusBadRequest, "Invalid app")
		return
	}

	var req struct {
		Anonymous bool           `json:"anonymous"`
		Service   string         `json:"service"`
		Method    string         `json:"method"`
		Args      map[string]any `json:"args"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
		app.RespondError(w, http.StatusBadRequest, "Invalid request")
		return
	}

	svc := strings.ToLower(strings.TrimSpace(req.Service))
	if svc == "" {
		app.RespondError(w, http.StatusBadRequest, "service is required")
		return
	}

	// Only registered services are reachable, and only the ones exposed to apps.
	if !sdkServiceAllowed(svc) && !appMethodAllowed(svc, req.Method) {
		app.RespondError(w, http.StatusNotFound, "Unknown service")
		return
	}

	caller := ""
	if _, acc := auth.TrySession(r); acc != nil {
		caller = acc.ID
	}
	if req.Anonymous {
		if !publicServiceRead(svc, req.Method) {
			app.RespondError(w, http.StatusForbidden, "This operation requires account approval")
			return
		}
		caller = ""
	}
	restricted := svc == "apps" || service.AccountScoped(svc)
	if restricted && !publicServiceRead(svc, req.Method) && caller == "" {
		app.RespondError(w, http.StatusUnauthorized, "Sign in to use this service")
		return
	}

	if restricted && !publicServiceRead(svc, req.Method) {
		if !auth.StrictCSRF(r) {
			app.RespondError(w, http.StatusForbidden, "Invalid form token")
			return
		}
		ep, ok := appMethod(svc, req.Method)
		if !ok || (ep.AppArgs != nil && !ep.AppArgs(req.Args)) {
			app.RespondError(w, http.StatusForbidden, "Request outside app permission")
			return
		}
	}

	if service.Destructive(svc, req.Method) {
		app.RespondError(w, http.StatusForbidden,
			"This action can only be taken by the person themselves, not by an app")
		return
	}

	// Bind identity server-side, on the context rather than in the arguments.
	// CallDynamic stamps it into the request and drops anything the app sent,
	// so an app can never read or write another user's data by naming them.
	args := req.Args
	if args == nil {
		args = map[string]any{}
	}

	ctx, cancel := context.WithTimeout(service.WithAccount(r.Context(), caller), sdkServiceTimeout)
	defer cancel()

	rsp, err := service.CallDynamic(ctx, svc, req.Method, args)
	if err != nil {
		app.RespondError(w, http.StatusBadRequest, err.Error())
		return
	}
	if ep, ok := appMethod(svc, req.Method); ok && ep.AppResult != nil {
		rsp = ep.AppResult(rsp)
	}
	app.RespondJSON(w, rsp)
}

// Scoped services opt in per method. Only bare method names are accepted,
// so the permission shown by the host matches the dispatched operation.
func appMethod(name, method string) (service.Endpoint, bool) {
	spec, ok := service.SpecFor(name)
	if ok && (name == "apps" || spec.Scoped) {
		for m, ep := range spec.Endpoints {
			if strings.ToLower(method) == strings.ToLower(m) && ep.AppPermission != "" && !ep.Destructive {
				return ep, true
			}
		}
	}
	return service.Endpoint{}, false
}

func appMethodAllowed(name, method string) bool {
	_, ok := appMethod(name, method)
	return ok
}

func appPermissions() string {
	out := map[string]string{}
	for _, spec := range service.Specs() {
		for m, ep := range spec.Endpoints {
			if appMethodAllowed(spec.Name, m) {
				out[spec.Name+"/"+strings.ToLower(m)] = ep.AppPermission
			}
		}
	}
	b, _ := json.Marshal(out)
	return string(b)
}

// sdkServiceAllowed covers whole services only. Scoped exceptions are
// never public and require per-method approval in the trusted parent.
func sdkServiceAllowed(name string) bool {
	if name == "apps" {
		return false
	}
	if service.AccountScoped(name) {
		return false
	}
	for _, s := range service.Services() {
		if s == name {
			return true
		}
	}
	return false
}

// handleSDKServices serves the catalogue at /apps/{slug}/sdk/services: which
// services an app can call and which methods each exposes, read from the live
// registry. The SDK uses it to build mu.<service>.<method>() accessors, so a
// newly registered service appears to apps with no SDK change.
func handleSDKServices(w http.ResponseWriter, r *http.Request, slug string) {
	if !slugRe.MatchString(slug) {
		app.RespondError(w, http.StatusBadRequest, "Invalid app")
		return
	}
	signedIn := false
	if _, acc := auth.TrySession(r); acc != nil {
		signedIn = true
	}

	type svcInfo struct {
		Name          string   `json:"name"`
		Methods       []string `json:"methods"`
		RequiresLogin bool     `json:"requires_login"`
	}
	out := []svcInfo{}
	for _, name := range service.Services() {
		if name != "apps" && !sdkServiceAllowed(name) && !service.AccountScoped(name) {
			continue
		}
		scoped := service.AccountScoped(name)
		if scoped && !signedIn {
			continue // don't advertise what this visitor can't call
		}
		eps, err := service.Endpoints(name)
		if err != nil {
			continue
		}
		methods := make([]string, 0, len(eps))
		for _, ep := range eps {
			m := ep
			if _, after, ok := strings.Cut(ep, "."); ok {
				m = after
			}
			// Not advertised either. The refusal above is what enforces it; this
			// is so the SDK does not build an accessor for something that will
			// always say no.
			if service.Destructive(name, m) || ((scoped || name == "apps") && !appMethodAllowed(name, m)) || (name == "apps" && !signedIn && !publicServiceRead(name, m)) {
				continue
			}
			methods = append(methods, strings.ToLower(m))
		}
		if len(methods) == 0 {
			continue
		}
		out = append(out, svcInfo{Name: name, Methods: methods, RequiresLogin: scoped})
	}
	app.RespondJSON(w, out)
}

// Public reads carry no viewer identity, incur no declared cost, and cannot
// mutate state. Unknown methods fail closed, even if a client forges the flag.
func publicServiceRead(name, method string) bool {
	if !sdkServiceAllowed(name) && !(name == "apps" && appMethodAllowed(name, method)) {
		return false
	}
	spec, ok := service.SpecFor(name)
	if !ok {
		return false
	}
	for m, ep := range spec.Endpoints {
		if strings.EqualFold(m, method) {
			return ep.Needs == service.Open && !ep.Writes && !ep.Destructive && ep.Cost == ""
		}
	}
	return false
}

func publicServiceReads() string {
	out := map[string]bool{}
	for _, spec := range service.Specs() {
		for method := range spec.Endpoints {
			if publicServiceRead(spec.Name, method) {
				out[spec.Name+"/"+strings.ToLower(method)] = true
			}
		}
	}
	b, _ := json.Marshal(out)
	return string(b)
}

// repeatableServiceReads lists only non-mutating methods available to apps.
// Each still needs an explicit page-scoped grant if it uses caller credits.
func repeatableServiceReads() string {
	out := map[string]bool{}
	for _, spec := range service.Specs() {
		allowed := sdkServiceAllowed(spec.Name)
		for method, ep := range spec.Endpoints {
			if (allowed || appMethodAllowed(spec.Name, method)) && !ep.Writes && !ep.Destructive {
				out[spec.Name+"/"+strings.ToLower(method)] = true
			}
		}
	}
	b, _ := json.Marshal(out)
	return string(b)
}
