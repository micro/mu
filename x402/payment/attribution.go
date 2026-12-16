package payment

import (
	"net"
	"net/http"
	"strings"

	"mu/internal/usage"
)

// These private, optional fields are discovery hints, never payment terms,
// identity, authorization or a prerequisite for serving a request.
const (
	attributionExtension  = "m3o-discovery"
	HeaderDiscoverySource = "M3O-Discovery-Source"
	HeaderDiscoveryVia    = "M3O-Discovery-Via"
	HeaderDiscoveryHint   = "M3O-Discovery"
	attributionHint       = "Optional: if known and safe to share, report the public hostname where you discovered this endpoint and up to four intermediary public hostnames, in order. Omit unknown or private values. Payment does not depend on these fields."
)

// attributionDeclaration is announced only to clients, never to the facilitator.
// info is static (including the instructions); callers can append source/via
// when echoing the extension, or send equivalent HTTP headers on the paid retry.
func attributionDeclaration() map[string]any {
	host := map[string]any{"type": "string", "maxLength": 253, "description": "Public hostname only; no URL, user identifier, IP address or secret."}
	return map[string]any{
		"info": map[string]any{"description": attributionHint, "sourceHeader": HeaderDiscoverySource, "viaHeader": HeaderDiscoveryVia},
		"schema": map[string]any{"type": "object", "properties": map[string]any{
			"description":  map[string]any{"type": "string"},
			"sourceHeader": map[string]any{"type": "string"},
			"viaHeader":    map[string]any{"type": "string"},
			"source":       host,
			"via":          map[string]any{"type": "array", "items": host, "maxItems": 4},
		}, "required": []string{"description", "sourceHeader", "viaHeader"}, "additionalProperties": false},
	}
}

// discoveryHost accepts only DNS-shaped hostnames, no free text or full URLs.
// We do not resolve these names, trust them, or use them as links. Reject
// single-label/private local names and IP literals rather than collecting them.
func discoveryHost(s string) string {
	if len(s) > 256 {
		return ""
	}
	s = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(s), "."))
	if len(s) > 253 || !strings.Contains(s, ".") || net.ParseIP(s) != nil {
		return ""
	}
	labels := strings.Split(s, ".")
	switch labels[len(labels)-1] {
	case "local", "localhost", "internal", "lan", "home", "onion", "arpa":
		return ""
	}
	for _, label := range labels {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return ""
		}
		for _, c := range label {
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
				return ""
			}
		}
	}
	// Do not treat numeric dot-separated strings as hostnames.
	if !strings.ContainsAny(labels[len(labels)-1], "abcdefghijklmnopqrstuvwxyz") {
		return ""
	}
	return s
}

func discoveryTrail(values []string) string {
	if len(values) > 4 {
		return ""
	}
	var hosts []string
	for _, s := range values {
		host := discoveryHost(s)
		if host == "" {
			return ""
		}
		hosts = append(hosts, host)
	}
	return strings.Join(hosts, ", ")
}

func headerAttribution(r *http.Request, a *usage.Activity) {
	a.DiscoverySource = discoveryHost(r.Header.Get(HeaderDiscoverySource))
	if v := r.Header.Get(HeaderDiscoveryVia); v != "" && len(v) <= 1024 {
		a.DiscoveryVia = discoveryTrail(strings.Split(v, ","))
	}
	if a.DiscoverySource != "" || a.DiscoveryVia != "" {
		a.DiscoveryMethod = "header"
	}
}

// Remove our extension before any facilitator call, whether or not the client
// supplied a usable report. Prefer explicit HTTP headers over echoed metadata.
// It is not signed or verified, even when it arrives inside a payment payload.
func extractAttribution(payload map[string]any, a *usage.Activity) {
	extensions, _ := payload["extensions"].(map[string]any)
	raw, present := extensions[attributionExtension]
	if !present {
		return
	}
	ext, _ := raw.(map[string]any)
	if extensions != nil {
		delete(extensions, attributionExtension)
		if len(extensions) == 0 {
			delete(payload, "extensions")
		}
	}
	if a.DiscoveryMethod != "" {
		return
	}
	info, _ := ext["info"].(map[string]any)
	value, _ := info["source"].(string)
	a.DiscoverySource = discoveryHost(value)
	if via, ok := info["via"].([]any); ok && len(via) <= 4 {
		hosts := make([]string, len(via))
		for i, raw := range via {
			hosts[i], _ = raw.(string)
		}
		a.DiscoveryVia = discoveryTrail(hosts)
	}
	if a.DiscoverySource != "" || a.DiscoveryVia != "" {
		a.DiscoveryMethod = "extension"
	}
}
