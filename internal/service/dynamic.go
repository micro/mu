package service

import (
	"context"
	"encoding/json"
	"fmt"
	"google.golang.org/protobuf/reflect/protoreflect"
	"sort"
	"strings"
)

// Endpoints returns the RPC endpoint names a registered service exposes
// (e.g. "Weather.Forecast"), sorted. External services use registry discovery.
func Endpoints(name string) ([]string, error) {
	if spec, ok := SpecFor(name); ok && Contract(spec.Name) != nil {
		var names []string
		for _, a := range spec.Actions() {
			names = append(names, a.RPC)
		}
		sort.Strings(names)
		return names, nil
	}
	ensure()
	svcs, err := reg.GetService(CanonicalName(name))
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []string
	for _, s := range svcs {
		for _, e := range s.Endpoints {
			if e.Name == "" || seen[e.Name] {
				continue
			}
			// Skip go-micro's built-in debug endpoints; they are not domain
			// capabilities and should not appear as callable methods.
			if strings.HasPrefix(e.Name, "Debug.") {
				continue
			}
			seen[e.Name] = true
			out = append(out, e.Name)
		}
	}
	sort.Strings(out)
	return out, nil
}

// ResolveEndpoint maps a friendly method name to a registered endpoint. Callers
// can use "forecast", "Weather.Forecast", or the legacy "Server.Forecast".
func ResolveEndpoint(svc, method string) (string, error) {
	eps, err := Endpoints(svc)
	if err != nil {
		return "", fmt.Errorf("unknown service %q", svc)
	}
	want := strings.ToLower(strings.TrimSpace(method))
	if want == "" {
		return "", fmt.Errorf("method is required")
	}
	if spec, ok := SpecFor(svc); ok && Contract(spec.Name) != nil {
		if prefix, m, split := strings.Cut(want, "."); split && strings.EqualFold(prefix, HandlerName(spec.Handler)) {
			want = m
		}
	}
	for _, ep := range eps {
		if strings.ToLower(ep) == want {
			return ep, nil
		}
		if _, m, ok := strings.Cut(ep, "."); ok && strings.ToLower(m) == want {
			return ep, nil
		}
	}
	return "", fmt.Errorf("unknown method %q on service %q (available: %s)",
		method, svc, strings.Join(methodNames(eps), ", "))
}

// methodNames strips the handler prefix for display: Server.Forecast -> forecast.
func methodNames(eps []string) []string {
	out := make([]string, 0, len(eps))
	for _, ep := range eps {
		if _, m, ok := strings.Cut(ep, "."); ok {
			out = append(out, strings.ToLower(m))
			continue
		}
		out = append(out, strings.ToLower(ep))
	}
	return out
}

// CallDynamic invokes a service method known only by name, passing and
// returning untyped maps. This is what lets a caller that has no compile-time
// knowledge of a service — an app using the SDK, the agent dispatching a tool,
// a service calling another service — still use it.
//
// Identity is never taken from args. It rides on the context, set with
// WithAccount at the boundary where a session exists, and everything downstream
// inherits it — so no dynamic caller can scope a call to someone else by naming
// them in the arguments.
func CallDynamic(ctx context.Context, svc, method string, args map[string]any) (map[string]any, error) {
	ep, err := ResolveEndpoint(svc, method)
	if err != nil {
		return nil, err
	}
	if args == nil {
		args = map[string]any{}
	}

	// Handlers read identity from the context alone, so an account_id in the
	// arguments is meaningless. Strip it anyway: it must not reach a handler
	// that might one day be tempted to read it.
	delete(args, "account_id")

	var input any = &args
	if spec, ok := SpecFor(svc); ok && spec.Adapt == nil && Contract(svc) != nil {
		_, name, _ := strings.Cut(ep, ".")
		m := Contract(svc).Methods().ByName(protoreflect.Name(name))
		if m == nil {
			return nil, fmt.Errorf("unknown service method %s", ep)
		}
		raw, err := json.Marshal(args)
		if err != nil {
			return nil, err
		}
		input, err = spec.DecodeInput(m, raw)
		if err != nil {
			return nil, fmt.Errorf("bad arguments: %w", err)
		}
	}
	var rsp map[string]any
	if err := Call(ctx, svc, ep, input, &rsp); err != nil {
		return nil, err
	}
	return rsp, nil
}
