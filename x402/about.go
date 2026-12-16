package x402

import (
	"html"
	"net/http"
	"net/url"
	"strings"

	"mu/internal/app"
	"mu/internal/origin"
	"mu/internal/settings"
	"mu/x402/payment"
)

// AboutHandler explains wallet-paid access and points to the configured host.
func AboutHandler(w http.ResponseWriter, r *http.Request) {
	body := `<div class="section-stack"><section><h2>Pay per call with USDC</h2><p>Use public tools from your own agent without a Micro account. Private account data still requires authorisation.</p><p>Send a request without payment to see the price. Your x402 client can then sign the payment and repeat the request. Discovery is free. Public x402 calls start at $0.01.</p></section>`
	host := strings.TrimSpace(settings.Get("X402_HOST"))
	if host != "" {
		if !strings.Contains(host, "://") {
			host = "https://" + host
		}
		if u, err := url.Parse(host); err == nil && u.Host != "" && (u.Scheme == "https" || u.Scheme == "http") {
			base := html.EscapeString(strings.TrimRight(u.Scheme+"://"+u.Host, "/"))
			body += `<section><h2>Connect your agent</h2><p><a href="` + base + `/SKILL.md">Agent skill</a> · <a href="` + base + `/tools">Tool catalogue</a></p><p>MCP endpoint: <code>` + base + `/mcp</code></p></section>`
			if payment.Enabled() && origin.Self() != "" && origin.Self() != u.Scheme+"://"+u.Host {
				list := endpointList(u.Scheme + "://" + u.Host)
				if len(list) > 0 {
					body += `<section><h2>Paid REST endpoints</h2><p>Choose POST in the <a href="https://agentic.market/validate">Agentic Market validator</a> and paste a URL below. Validation is free. <a href="` + base + `/endpoints">Copy URLs, examples and commands</a>.</p>`
					for _, e := range list {
						body += `<details><summary><strong>` + html.EscapeString(e.Name) + `</strong> · ` + e.Price + ` per call</summary><p>` + html.EscapeString(e.Description) + `</p><pre>` + html.EscapeString(e.Example) + `</pre></details><p>POST <code>` + html.EscapeString(e.URL) + `</code></p>`
					}
					body += "</section>"
				}
			}
		}
	} else {
		body += `<p>A separate x402 host is not configured on this instance.</p>`
	}
	body += `<div class="form-actions"><a href="/tools">Tools and prices</a><a href="/api">API reference</a><a href="/developers">Use your Micro account</a></div></div>`
	app.Respond(w, r, app.Response{Title: "x402", Description: "Service access with wallet payments", HTML: body})
}
