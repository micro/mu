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
	body := `<div class="page-stack wallet-guide">
<section class="guest-welcome"><h1>Pay per call with x402</h1>
<p>Give your agent a wallet and let it pay for the tools it uses. A website or app can use the same public tools with USDC on Base. No Micro account is required.</p>
<div class="form-actions"><a class="btn" href="/tools">Explore tools and prices</a><a href="#connect">Connect your agent</a></div></section>
<section class="home-story"><div><h2>From a request to a working app</h2>
<p>Ask an agent to build a weekend planner. It can check the forecast, find nearby places and publish an interactive guide. You get a link to open and share.</p>
<p>The agent pays once to publish the app. People can then open the link for free.</p></div>
<div class="day-example"><h2>How payment works</h2>
<ol><li>Send a request without payment. The server returns HTTP 402 with the price and payment details.</li>
<li>Check the amount against your budget. Approve the payment in your x402 client.</li>
<li>The client signs and retries the request. The tool returns its result.</li></ol>
<p>Discovery is free. Private account data still requires authorisation.</p></div></section>`
	connected := false
	host := strings.TrimSpace(settings.Get("X402_HOST"))
	if host != "" {
		if !strings.Contains(host, "://") {
			host = "https://" + host
		}
		if u, err := url.Parse(host); err == nil && u.Host != "" && u.User == nil && (u.Scheme == "https" || u.Scheme == "http") {
			connected = true
			base := html.EscapeString(strings.TrimRight(u.Scheme+"://"+u.Host, "/"))
			primary := origin.Self()
			if primary == "" {
				primary = app.BaseURL(r)
			}
			body += `<section id="connect"><h2>Connect your agent</h2>`
			if !strings.EqualFold(primary, u.Scheme+"://"+u.Host) {
				body += `<p>Micro uses <strong>` + html.EscapeString(u.Host) + `</strong> for wallet payments. Choose the MCP endpoint that matches how you want to pay.</p>
 <div class="grid grid-2">
 <div class="record-card"><h3>Pay per call with USDC</h3><p>Use an x402 client and a wallet to call public tools.</p><code>` + base + `/mcp</code>
 <p><a href="` + base + `/SKILL.md">Set up x402</a> · <a href="` + base + `/tools">Browse tools</a></p></div>
 <div class="record-card"><h3>Use your Micro account</h3><p>Connect with your account to use credits and access the services you authorise.</p><code>` + html.EscapeString(primary) + `/mcp</code>
 <p><a href="/developers#connect">Connect your account</a></p></div></div>`
			} else {
				body += `<p>Connect your x402 client to <code>` + base + `/mcp</code> to pay for public tools with a wallet.</p><a href="` + base + `/SKILL.md">Set up x402</a>`
			}
			body += "</section>"
			if payment.Enabled() && origin.Self() != "" && origin.Self() != u.Scheme+"://"+u.Host {
				list := endpointList(u.Scheme + "://" + u.Host)
				if len(list) > 0 {
					body += `<section><h2>Paid REST endpoints</h2><p>Expand a tool for its POST URL and example request. <a href="` + base + `/endpoints">Copy requests and validation commands</a>.</p>`
					for _, e := range list {
						body += `<details><summary><strong>` + html.EscapeString(e.Name) + `</strong> · ` + e.Price + ` per call</summary><p>POST <code>` + html.EscapeString(e.URL) + `</code></p><p>` + html.EscapeString(e.Description) + `</p><pre>` + html.EscapeString(e.Example) + `</pre></details>`
					}
					body += "</section>"
				}
			}
		}
	}
	if !connected {
		body += `<section id="connect"><h2>Connect your agent</h2><p>This server has no x402 host configured. You can still use the Micro API with an account.</p></section>`
	}
	body += `<div class="form-actions"><a href="/api">API reference</a><a href="/developers">Developer guide</a></div></div>`
	app.Respond(w, r, app.Response{Title: "x402", Description: "Service access with wallet payments", HTML: app.PublicHub("x402", body)})
}
