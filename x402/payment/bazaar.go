package payment

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	x402 "github.com/x402-foundation/x402/go"
	"github.com/x402-foundation/x402/go/extensions/bazaar"
	xhttp "github.com/x402-foundation/x402/go/http"

	"mu/internal/origin"
	"mu/internal/settings"
)

const mcpTransport = "streamable-http"

// BazaarLookup is wired by the server to the MCP registry. It returns the
// canonical tool name, description and input schema for a priced operation.
var BazaarLookup func(op string) (name, description string, inputSchema map[string]any, ok bool)

// BazaarExtensions describes one paid MCP tool for the x402 Bazaar. It is
// emitted only when the resource is on an alternate public host (for example
// m3o.com in front of micro.mu), so self-hosted Mu instances remain
// private-by-default while an explicitly exposed machine surface is findable.
func BazaarExtensions(op, resource string) map[string]any {
	if !alternatePublicResource(resource) || BazaarLookup == nil {
		return nil
	}
	name, description, inputSchema, ok := BazaarLookup(op)
	if !ok || strings.TrimSpace(name) == "" {
		return nil
	}
	if inputSchema == nil {
		inputSchema = map[string]any{"type": "object", "properties": map[string]any{}}
	}

	if u, err := url.Parse(resource); err != nil || u.Path != "/mcp" {
		return nil
	}
	input := map[string]any{
		"type":        "mcp",
		"toolName":    name,
		"inputSchema": inputSchema,
		"transport":   mcpTransport,
	}
	if d := strings.TrimSpace(description); d != "" {
		input["description"] = d
	}

	inputProps := map[string]any{
		"type":        map[string]any{"type": "string", "const": "mcp"},
		"toolName":    map[string]any{"type": "string"},
		"inputSchema": map[string]any{"type": "object"},
		"transport":   map[string]any{"type": "string", "enum": []string{mcpTransport}},
	}
	if name == "apps_publish" {
		input["example"] = map[string]any{"name": "Hello", "html": "<h1>Hello</h1>"}
		inputProps["example"] = inputSchema
	}
	if _, ok := input["description"]; ok {
		inputProps["description"] = map[string]any{"type": "string"}
	}

	return map[string]any{
		"bazaar": map[string]any{
			"info": map[string]any{"input": input},
			"schema": map[string]any{
				"$schema": "https://json-schema.org/draft/2020-12/schema",
				"type":    "object",
				"properties": map[string]any{
					"input": map[string]any{
						"type":                 "object",
						"properties":           inputProps,
						"required":             []string{"type", "toolName", "inputSchema"},
						"additionalProperties": false,
					},
				},
				"required": []string{"input"},
			},
		},
	}
}

func alternatePublicResource(resource string) bool {
	u, err := url.Parse(strings.TrimSpace(resource))
	if err != nil || u.Hostname() == "" {
		return false
	}
	configured := configuredHost()
	return configured != "" && strings.ToLower(u.Hostname()) != configured
}

func configuredHost() string {
	if v := strings.TrimSpace(settings.Get("MU_DOMAIN")); v != "" {
		v = strings.TrimPrefix(strings.TrimPrefix(v, "https://"), "http://")
		if u, err := url.Parse("https://" + v); err == nil {
			return strings.ToLower(u.Hostname())
		}
	}
	if v := strings.TrimSpace(settings.Get("APP_URL")); v != "" {
		if u, err := url.Parse(v); err == nil {
			return strings.ToLower(u.Hostname())
		}
	}
	return ""
}

// Use the SDK for discovery only. Mu settles after validating the submitted HTML.
var discoveryServer = x402.Newx402ResourceServer().RegisterExtension(bazaar.BazaarResourceServerExtension)

// RESTLookup is wired to the gateway's tool registry without importing the API here.
var RESTLookup func(path, method, op string) (description string, extensions map[string]any)

func restDiscovery(r *http.Request, op, resource string) (string, map[string]any) {
	if RESTLookup == nil || !origin.IsX402Host(r) || !alternatePublicResource(resource) {
		return "", nil
	}
	return RESTLookup(r.URL.Path, r.Method, op)
}

// RESTExtensions describes the JSON envelope returned by api.RESTHandler.
func RESTExtensions(path, method string, inputSchema, input map[string]any) map[string]any {
	output := &bazaar.OutputConfig{
		Example: map[string]any{"result": "Example response"},
		Schema: bazaar.JSONSchema{"type": "object", "required": []string{"result"}, "properties": map[string]any{
			"result": map[string]any{"type": "string"}, "data": map[string]any{"type": "object"},
		}},
	}
	if path == "/api/v1/apps/publish" {
		input = map[string]any{"name": "Hello", "html": "<html><body><h1>Hello</h1></body></html>"}
		output = publishOutput()
	}
	bodyType := bazaar.BodyTypeJSON
	if method == http.MethodGet {
		bodyType = ""
	}
	ext, err := bazaar.DeclareDiscoveryExtension(method, input, inputSchema, bodyType, output)
	if err != nil {
		return nil
	}
	return discoveryServer.EnrichExtensions(map[string]any{bazaar.BAZAAR.Key(): ext},
		xhttp.HTTPRequestContext{Method: method, Path: path, RoutePattern: path})
}

func publishOutput() *bazaar.OutputConfig {
	const slug = "app-00000000-0000-4000-8000-000000000001"
	data := map[string]string{"slug": slug, "url": origin.Self() + "/apps/" + slug}
	result, _ := json.Marshal(data)
	output := &bazaar.OutputConfig{
		Example: map[string]any{"data": data, "result": string(result)},
		Schema: bazaar.JSONSchema{
			"type": "object", "required": []string{"data", "result"},
			"properties": map[string]any{
				"data": map[string]any{
					"type": "object", "required": []string{"slug", "url"},
					"properties": map[string]any{
						"slug": map[string]any{"type": "string"},
						"url":  map[string]any{"type": "string", "format": "uri"},
					},
				},
				"result": map[string]any{"type": "string"},
			},
		},
	}
	return output
}
