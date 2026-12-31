package apps

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"mu/internal/quota"
	"mu/internal/service"
)

type SDKRequest struct {
	Service string `json:"service,omitempty" description:"Service name. Omit to discover the runtime and supported services."`
	Method  string `json:"method,omitempty" description:"Method name within the service. Include to get its TypeScript contract."`
}
type SDKResponse struct {
	Runtime  string      `json:"runtime,omitempty"`
	Services []string    `json:"services,omitempty"`
	Methods  []SDKMethod `json:"methods,omitempty"`
	Contract string      `json:"contract,omitempty"`
	Example  string      `json:"example,omitempty"`
}
type SDKMethod struct {
	Name       string `json:"name"`
	Access     string `json:"access"`
	Permission string `json:"permission,omitempty"`
	Writes     bool   `json:"writes"`
	Credits    int    `json:"credits"`
}

// SDK describes what a saved app can ask for, never the caller's grants.
// Return one contract at a time so large services don't crowd out the prompt.
func (Server) SDK(_ context.Context, req *SDKRequest, rsp *SDKResponse) error {
	svc, method := strings.TrimSpace(req.Service), strings.TrimSpace(req.Method)
	if svc == "" {
		if method != "" {
			return errors.New("specify service with method")
		}
		rsp.Runtime = fmt.Sprintf("apps_preview: free unlisted HTML for 24 hours, inline CSS and JS only, no window.mu, services or persistence. Never include private data. apps_create: save supplied HTML privately when signed in. Limit %d KiB. apps_build: generate with Micro for %d credits, AI edit %d. Saved apps use mu.user(), mu.store.get/set/del/keys, mu.db.create/get/list/update/del, mu.pay.open(itemKey, requestID), mu.services() and mu.service(service, method, args). Purchases require configured items and buyer confirmation. Check service then method via apps_sdk. Credits are declared base costs. Visitor grants, argument restrictions, limits and additional charges may apply.", MaxHTMLSize/1024, quota.OperationCost(quota.OpAppBuild), quota.OperationCost(quota.OpAppEdit))
		rsp.Example = "await mu.store.set('theme', 'dark'); const theme = await mu.store.get('theme')"
	}
	live := make(map[string]bool)
	for _, name := range service.Services() {
		live[name] = true
	}
	for _, spec := range service.Specs() {
		if !live[spec.Name] {
			continue
		}
		if svc != "" && !strings.EqualFold(spec.Name, svc) {
			continue
		}
		for _, a := range spec.Actions() {
			if method != "" && !strings.EqualFold(method, a.Method) {
				continue
			}
			if a.Destructive || a.Needs == service.Operator || ((spec.Scoped || spec.Name == "apps") && !appMethodAllowed(spec.Name, a.Method)) {
				continue
			}
			if svc == "" {
				rsp.Services = append(rsp.Services, spec.Name)
				break
			}
			m := SDKMethod{Name: a.Method, Access: "account", Permission: a.AppPermission, Writes: a.Writes}
			if !spec.Scoped && a.Needs == service.Open && !a.Writes && a.Cost == "" {
				m.Access = "public"
			} else if a.AppPermission != "" {
				m.Access = "approval"
			}
			if a.Cost != "" {
				m.Credits = quota.OperationCost(a.Cost)
			}
			rsp.Methods = append(rsp.Methods, m)
			if method != "" {
				spec.Endpoints = map[string]service.Endpoint{a.Method: a.Endpoint}
				rsp.Contract = service.TypeScriptSDK([]service.Spec{spec})
				rsp.Example = fmt.Sprintf("await mu.service(%q, %q, args)", spec.Name, a.Method)
				return nil
			}
		}
	}
	if svc != "" && len(rsp.Methods) == 0 {
		return errors.New("unknown or unavailable app service or method")
	}
	sort.Slice(rsp.Methods, func(i, j int) bool { return rsp.Methods[i].Name < rsp.Methods[j].Name })
	return nil
}
