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
	enabled := payment.Enabled()
	host := strings.TrimSpace(settings.Get("X402_HOST"))
	if host != "" && !strings.Contains(host, "://") {
		host = "https://" + host
	}
	u, err := url.Parse(host)
	local, _ := url.Parse(primary)
	separate := enabled && err == nil && u.Hostname() != "" && u.User == nil && (u.Scheme == "https" || u.Scheme == "http") && local != nil && !strings.EqualFold(local.Hostname(), u.Hostname())
	walletBase := html.EscapeString(primary)
	walletName := "this workspace"
	if separate {
		walletBase = html.EscapeString(u.Scheme + "://" + u.Host)
		walletName = html.EscapeString(u.Hostname())
		if strings.Count(u.Hostname(), ".") == 1 {
			walletName = html.EscapeString(x402Name())
		}
	}

	body := `<div class="page-stack wallet-guide"><section class="guest-welcome"><h1>Pay per call with x402</h1>
<p>With x402, an agent can pay for a single task, like looking up a forecast, using a wallet. The service quotes a price before the agent pays.</p>`
	if !enabled {
		body += `<p>This workspace does not accept x402 payments. You can still connect an agent to your account.</p>`
	} else {
		body += `<p>For supported public tools, a wallet can pay without a Micro account. Private data still requires your permission.</p>`
	}
	body += `<div class="form-actions">`
	if separate {
		body += `<a class="btn" href="` + walletBase + `/tools">Explore ` + walletName + ` tools and prices</a>`
	} else {
		body += `<a class="btn" href="/tools">Explore tools and prices</a>`
	}
	if signedIn {
		body += `<a href="/wallet">View my wallet</a>`
	} else {
		body += `<a href="/developers#connect">Connect your agent</a>`
	}
	body += `</div></section><section class="home-story"><div><h2>Use your Micro account</h2>
<p>Connect an agent to your workspace using a Services token. The token grants access to the services you permit; metered account calls use your credits.</p><code>` + html.EscapeString(primary) + `/mcp</code><p><a href="/developers#connect">Account connection guide</a></p>`
	if enabled {
		body += `<p>Supported metered tools can also return an x402 challenge here if you call without account credentials or run out of credits.</p>`
	}
	body += `</div>`
	if enabled {
		body += `<div class="day-example" id="connect"><h2>Pay with a wallet</h2>`
		if separate {
			body += `<p><strong>` + walletName + `</strong> is the dedicated developer site for wallet payments and public tool discovery. Use its MCP or REST API with an x402-compatible client, without Micro account credentials. It also prices eligible public tools that are otherwise unmetered on the workspace.</p>`
		} else {
			body += `<p>Use the same MCP address in an x402-compatible client without account credentials to pay for supported metered tools.</p>`
		}
		body += `<code>` + walletBase + `/mcp</code>
<p>On a payable call, the service returns HTTP 402 with a price and payment instructions (the <code>PAYMENT-REQUIRED</code> header in x402 v2). Your client checks the terms against your budget, signs an approved payment and retries the request.</p>`
		if separate {
			body += `<p><a href="` + walletBase + `/endpoints">Discover paid REST endpoints</a> · <a href="` + walletBase + `/">Visit ` + walletName + `</a></p>`
		}
		body += `</div>`
	}
	body += `</section>`
	if separate && origin.Self() != "" {
		list := endpointList(u.Scheme + "://" + u.Host)
		if len(list) > 0 {
			body += `<section><details><summary>Paid REST endpoints on ` + walletName + `</summary>`
			for _, e := range list {
				body += `<details><summary><strong>` + html.EscapeString(e.Name) + `</strong> · ` + e.Price + ` per call</summary><p>POST <code>` + html.EscapeString(e.URL) + `</code></p><p>` + html.EscapeString(e.Description) + `</p><pre>` + html.EscapeString(e.Example) + `</pre></details>`
			}
			body += "</details></section>"
		}
	}
	return body + `<div class="form-actions"><a href="/api">API reference</a><a href="/developers">Developer guide</a></div></div>`
}
