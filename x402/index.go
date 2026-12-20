package x402

import (
	"fmt"
	"mu/internal/app"
	"net/http"
	"strings"

	"mu/internal/origin"
	"mu/internal/settings"
	x402 "mu/x402/payment"
)

const x402Description = "Tools for agents"

// IsHost reports whether the request came through the optional x402 host.
// The host is only a second public identity for this same Mu process; it does
// not enable, disable or partition any tools.
func IsHost(r *http.Request) bool { return origin.IsX402Host(r) }

// indexHandler offers a browser landing page and preserves plain-text discovery.
func indexHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Add("Vary", "Accept")
	if strings.Contains(r.Header.Get("Accept"), "text/html") {
		body := developerHome(r)
		app.Respond(w, r, app.Response{Title: "Tools for agents", HTML: body})
		return
	}
	name := x402Name()
	base := strings.TrimRight(origin.URL(r), "/")
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	fmt.Fprintf(w, "%s\n%s\n\n", name, x402Description)
	fmt.Fprintf(w, "MCP: %s/mcp\nTools: %s/tools\nAPI: %s/api/v1/\nLLMs: %s/llms.txt\n", base, base, base, base)
	fmt.Fprintln(w, "\n"+hostPaymentDescription()+" MCP tools/list is the canonical live catalogue.")
}

// x402Name is deliberately derived rather than configured. An x402 hostname
// is the operator's machine-facing identity: m3o.com becomes M3O, foobar.com
// becomes FOOBAR. A normal one-host Mu install has no second identity to name.
func x402Name() string {
	v := strings.TrimSpace(settings.Get("X402_HOST"))
	if v == "" {
		return "Micro"
	}
	v = strings.TrimPrefix(strings.TrimPrefix(v, "https://"), "http://")
	if i := strings.IndexByte(v, '/'); i >= 0 {
		v = v[:i]
	}
	if i := strings.IndexByte(v, ':'); i >= 0 {
		v = v[:i]
	}
	parts := strings.Split(v, ".")
	if len(parts) >= 2 {
		return strings.ToUpper(parts[len(parts)-2])
	}
	if v != "" {
		return strings.ToUpper(v)
	}
	return "Micro"
}

func hostPaymentDescription() string {
	if x402.Enabled() {
		return "Priced calls use HTTP 402/x402."
	}
	return "Direct x402 payments are not enabled on this instance. Use a service token for account access."
}
