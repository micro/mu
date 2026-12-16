package x402

import (
	"html"
	"net/http"
	"net/url"
	"strings"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/origin"
	"mu/internal/settings"
	"mu/x402/payment"
)

func AboutHandler(w http.ResponseWriter, r *http.Request) {
	_, acc := auth.TrySession(r)
	w.Header().Set("Cache-Control", "private, no-store")
	body := workspacePaymentGuide(app.BaseURL(r), acc != nil)
	if acc == nil {
		body = app.PublicHub("x402", body)
	}
	app.Respond(w, r, app.Response{Title: "x402", Description: "How agents pay for tools", HTML: body})
}

func workspacePaymentGuide(primary string, signedIn bool) string {
	body := `<div class="page-stack wallet-guide"><section class="guest-welcome"><h1>Pay per call with x402</h1>
<p>With x402, an agent can pay for a single task, like looking up a forecast, using a wallet. The service quotes a price before the agent pays.</p>`
	enabled := payment.Enabled()
	if !enabled {
		body += `<p>This workspace does not accept x402 payments. You can still connect an agent to your account.</p>`
	} else {
		body += `<p>For supported public tools, a wallet can pay in USDC without a Micro account. Private data still requires your permission.</p>`
	}
	body += `<div class="form-actions"><a class="btn" href="/tools">Explore tools and prices</a>`
	if signedIn {
		body += `<a href="/wallet">View my wallet</a>`
	} else {
		body += `<a href="/developers#connect">Connect your agent</a>`
	}
	body += `</div></section><section class="home-story"><div><h2>Use your Micro account</h2><p>Connect your agent to this workspace with MCP. Sign in to grant access to your services. Paid account calls use your credits.</p><code>` + html.EscapeString(primary) + `/mcp</code><p><a href="/developers#connect">Connection guide</a></p></div>
<div class="day-example"><h2>How wallet payments work</h2><ol><li>The service returns HTTP 402 with a price and payment instructions.</li><li>Your client checks the price against your budget.</li><li>If approved, the client signs the payment and retries the request.</li></ol></div></section>`
	host := strings.TrimSpace(settings.Get("X402_HOST"))
	if host != "" && !strings.Contains(host, "://") {
		host = "https://" + host
	}
	u, err := url.Parse(host)
	local, _ := url.Parse(primary)
	if enabled && err == nil && u.Hostname() != "" && u.User == nil && (u.Scheme == "https" || u.Scheme == "http") && local != nil && !strings.EqualFold(local.Hostname(), u.Hostname()) {
		base := html.EscapeString(u.Scheme + "://" + u.Host)
		name := html.EscapeString(u.Hostname())
		if strings.Count(u.Hostname(), ".") == 1 {
			name = html.EscapeString(x402Name())
		}
		body += `<section id="connect"><h2>For developers</h2><p>` + name + ` is our separate developer site for wallet payments. Use it to build apps and agents that pay for public tools directly. You can keep using Micro here with your account.</p>
<details><summary>Connect to ` + name + ` with a wallet</summary><p>Use this MCP address in an x402 client with a wallet. Leave out your Micro credentials.</p><code>` + base + `/mcp</code><p><a target="_blank" rel="noopener noreferrer" href="` + base + `/">Open ` + name + ` in a new tab</a></p></details>`
		if origin.Self() != "" {
			list := endpointList(u.Scheme + "://" + u.Host)
			if len(list) > 0 {
				body += `<details><summary>Paid REST endpoints on ` + name + `</summary>`
				for _, e := range list {
					body += `<details><summary><strong>` + html.EscapeString(e.Name) + `</strong> · ` + e.Price + ` per call</summary><p>POST <code>` + html.EscapeString(e.URL) + `</code></p><p>` + html.EscapeString(e.Description) + `</p><pre>` + html.EscapeString(e.Example) + `</pre></details>`
				}
				body += "</details>"
			}
		}
		body += "</section>"
	} else if enabled {
		body += `<section id="connect"><h2>Use a wallet</h2><p>Use the same MCP address above in an x402 client without account credentials. Check for a payment request on supported metered tools.</p></section>`
	}
	return body + `<div class="form-actions"><a href="/api">API reference</a><a href="/developers">Developer guide</a></div></div>`
}
