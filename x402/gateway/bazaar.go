package gateway

import (
	"net/http"
	"sort"
	"strings"

	"mu/internal/api"
	"mu/internal/quota"
	"mu/internal/service"
	x402 "mu/x402/payment"
)

func init() {
	x402.RESTLookup = restListing
	x402.BazaarLookup = func(name, op string) (string, map[string]any, map[string]any, bool) {
		t, ok := api.ToolByName(name)
		if !ok || t.Name != name || t.WalletOp != op || !publicPaidTool(t) {
			return "", nil, nil, false
		}
		return t.Description, api.ToolSchema(t), ExampleInput(t), true
	}
}

func publicPaidTool(t api.Tool) bool {
	if t.AccountOnly || t.OperatorOnly || t.WalletOp == "" || !quota.Metered(t.WalletOp) {
		return false
	}
	// Derived paid handlers set OptionalAuth only on open methods. A
	// caller-scoped method may accept a wallet but depend on private state.
	if t.Name == publishName {
		return true
	}
	if t.HandleCall != nil && !t.OptionalAuth {
		return false
	}
	return service.PublicTool(t.Name) && !api.ToolNeedsAuth(t.Name)
}

// PaidRESTPaths lists one JSON POST URL per discoverable tool, including
// read-only tools that also support GET with scalar query parameters.
func PaidRESTPaths() []string {
	var paths []string
	for _, t := range api.Tools() {
		if !publicPaidTool(t) {
			continue
		}
		path := api.RESTPrefix + strings.Replace(t.Name, "_", "/", 1)
		if api.RESTToolName(path) == t.Name {
			paths = append(paths, path)
		}
	}
	sort.Strings(paths)
	return paths
}

// restListing resolves the route itself. Different tools can share a billing
// operation (weather_lookup and weather_forecast, for example).
func restListing(path, method, op string) (string, map[string]any) {
	name := api.RESTToolName(path)
	t, ok := api.ToolByName(name)
	if !ok || t.Name != name || t.WalletOp != op || !publicPaidTool(t) || path != api.RESTPrefix+strings.Replace(name, "_", "/", 1) {
		return "", nil
	}
	if method != http.MethodPost && (method != http.MethodGet || service.ChangingTool(name)) {
		return "", nil
	}
	if method == http.MethodGet {
		for _, p := range t.Params {
			if p.Required && (p.Type == "array" || p.Type == "object") {
				return "", nil
			}
		}
	}
	return t.Description, x402.RESTExtensions(path, method, api.ToolSchema(t), ExampleInput(t))
}

// ExampleInput returns synthetic arguments shared by discovery and the catalogue.
func ExampleInput(t api.Tool) map[string]any {
	if t.Name == publishName {
		return map[string]any{"name": "Hello", "html": "<html><body><h1>Hello</h1></body></html>"}
	}
	input := map[string]any{}
	for _, p := range t.Params {
		if p.Required || p.Name == "place" || p.Name == "near" || p.Name == "from" || p.Name == "to" {
			input[p.Name] = exampleParam(p)
		}
	}
	return input
}

// Use synthetic examples only. Never publish arguments from a paid request.
func exampleParam(p api.ToolParam) any {
	switch p.Type {
	case "number", "integer":
		switch p.Name {
		case "lat":
			return 51.5074
		case "lon":
			return -0.1278
		}
		return 1
	case "boolean":
		return true
	case "array":
		return []string{"Heathrow", "Gatwick"}
	case "object":
		return map[string]any{}
	}
	switch p.Name {
	case "url":
		return "https://example.com/"
	case "query":
		return "coffee shops in London"
	case "place", "near", "from":
		return "London, UK"
	case "to":
		if strings.Contains(strings.ToLower(p.Description), "language") {
			return "French"
		}
		return "Oxford, UK"
	case "text":
		return "The train leaves London at noon."
	case "schema":
		return "departure city and time"
	case "labels":
		return "travel, sport, music"
	case "prompt":
		return "A red train in the countryside"
	}
	return "example"
}
