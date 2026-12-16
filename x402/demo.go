package x402

import (
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"strings"

	"mu/internal/api"
	"mu/internal/origin"
	"mu/x402/payment"
)

func stats() string {
	groups := api.Groups()
	count, services := 0, 0
	for _, g := range groups {
		count += len(g.Tools)
		if g.Label != "Platform" {
			services++
		}
	}
	return fmt.Sprintf(`<div class="metrics"><span><b>%d</b>Tools</span><span><b>%d</b>Services</span><a href="/mcp"><b>MCP</b>Connect an agent</a><a href="/api"><b>REST</b>Call the API</a>%s</div>`, count, services, paymentMetric())
}

func paymentMetric() string {
	if payment.Enabled() {
		return `<a href="/endpoints"><b>x402</b>Pay per call</a>`
	}
	return ""
}

func demo(r *http.Request, name string) string {
	list := paidEndpoints(r)
	for _, e := range list {
		if e.Name == name || (name == "" && e.Name == "web_search") {
			return terminal(e)
		}
	}
	if name == "" && len(list) > 0 {
		for _, e := range list {
			if e.Name != "apps_publish" {
				return terminal(e)
			}
		}
	}
	return ""
}

// The examples are inert. Switching protocols never makes a tool call.
func terminal(e endpoint) string {
	esc := html.EscapeString
	rpc, _ := json.MarshalIndent(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": e.Name, "arguments": json.RawMessage(e.Example)}}, "", "  ")
	quote := func(v string) string { return "'" + strings.ReplaceAll(v, "'", "'\\''") + "'" }
	curl := "curl -i -X POST " + quote(e.URL) + " \\\n  -H 'Content-Type: application/json' \\\n  -d " + quote(e.Example)
	panel := func(id, label, code string, first bool) string {
		check := ""
		if first {
			check = " checked"
		}
		return `<input type="radio" name="protocol" id="example-` + id + `"` + check + `><label for="example-` + id + `">` + label + `</label><div><pre>` + esc(code) + `</pre><button type="button" data-rest-copy>Copy</button></div>`
	}
	return `<section class="demo" aria-label="Request examples"><div class="terminal"><div class="term-head"><strong>` + esc(e.Name) + `</strong><span>` + esc(e.Price) + ` / call</span></div><div class="protocol">` + panel("rest", "REST", curl, true) + panel("mcp", "MCP", string(rpc), false) + panel("pay", "x402", "POST "+e.URL+"\n\n402  PAYMENT-REQUIRED\nCheck "+e.Price+", recipient and network.\n\nSign with an approved wallet. Retry once with PAYMENT-SIGNATURE.\n\n200  PAYMENT-RESPONSE\nRead the result and settlement receipt.", false) + `</div><small>Illustrative exchange. No payment is sent.</small></div></section>`
}

func developerHome(r *http.Request) string {
	tagline, extra, metric := "Connect with a service token.", "", "MCP / REST"
	if payment.Enabled() {
		tagline = "One catalogue. Pay per call with x402."
		metric += " / x402"
		extra = `<a href="/endpoints">REST endpoints</a> <a href="/SKILL.md">Agent skill</a>`
	}
	return `<section class="intro"><div><small>` + metric + `</small><h1>Tools for<br>agents.</h1><p>Search the web, check the weather, follow markets and more. ` + tagline + `</p><div class="actions"><a class="btn" href="/tools">Explore tools</a><a href="#connect">Connect your agent</a></div></div>` + demo(r, "") + `</section>` + stats() + `<section class="picks"><small>Featured tools</small><h2>Start with these.</h2>` + featuredToolsHTML() + `<a href="/tools">Browse all tools →</a></section>` + paymentGuide() + `<section class="connect-band" id="connect"><div><h2>Ready for your agent</h2><p>Use Streamable HTTP with your MCP client or send a JSON request over REST.</p><div class="actions"><a href="/mcp">MCP</a><a href="/api">HTTP API</a>` + extra + `</div></div><div><pre>` + html.EscapeString(origin.URL(r)) + `/mcp</pre><button data-rest-copy type="button">Copy MCP URL</button></div></section>`
}

func paymentGuide() string {
	if !payment.Enabled() {
		return ""
	}
	return `<section class="guide"><h2>One catalogue, two ways to pay.</h2><div><article><h3>Account credits</h3><p>Use a service token for eligible calls. Check your balance and usage in your account.</p><a href="/account/tokens">Get a token</a></article><article><h3>x402 without an account</h3><p>Send a public request, check the price in the 402 response and sign with your wallet before retrying.</p><a href="/pricing">View pricing</a></article></div></section>`
}
