// Package x402 owns the developer host: browser account flows, discovery and
// routing. Billing, payment settlement and the API gate live below this package.
package x402

import (
	"embed"
	"fmt"
	"net/http"
	"strings"

	"mu/internal/api"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/origin"
	"mu/internal/quota"
	"mu/service/wallet"
	"mu/x402/billing"
	"mu/x402/gateway"
	"mu/x402/payment"
)

//go:embed style.css
var assets embed.FS

// Handler is the sole entry point for the configured x402 host. Unknown paths
// never fall through into Micro's consumer pages.
func Handler(w http.ResponseWriter, r *http.Request) {
	r = browserSession(r)
	if len(r.URL.Path) > 1 {
		r.URL.Path = strings.TrimSuffix(r.URL.Path, "/")
	}
	r = app.WithRenderer(r, renderHTML)
	w.Header().Set("Cache-Control", "private, no-store")
	if r.URL.Path == "/openapi.json" {
		openAPI(w, r)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/jobs/") {
		jobHandler(w, r)
		return
	}
	if api.ToolDispatch(r.URL.Path) {
		gateway.Handler(http.HandlerFunc(protocolHandler)).ServeHTTP(w, r)
		return
	}
	// Provider webhooks authenticate their own signatures, without browser cookies.
	if r.URL.Path == "/stripe/webhook" {
		billing.HandleStripeWebhook(w, r)
		return
	}
	switch r.URL.Path {
	case "/oauth/register":
		auth.OAuthRegisterHandler(w, r)
		return
	case "/oauth/token":
		auth.OAuthTokenHandler(w, r)
		return
	case "/.well-known/oauth-authorization-server":
		auth.OAuthMetadataHandler(w, r)
		return
	case "/.well-known/oauth-protected-resource":
		auth.OAuthResourceHandler(w, r)
		return
	}
	if strings.Contains(r.Header.Get("Accept"), "text/html") && !app.WantsJSON(r) && !app.SendsJSON(r) {
		response := &browserResponse{ResponseWriter: w, request: r}
		defer response.finish()
		w = response
	}
	if r.Method == http.MethodPost {
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	}
	auth.SetCSRFCookie(w, r)
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		if !browserOriginAllowed(r) {
			app.Forbidden(w, r, "Reopen this page and try again.")
			return
		}
		if !auth.StrictCSRF(r) {
			app.Forbidden(w, r, "Reload this page and try again.")
			return
		}
	}
	path := strings.TrimSuffix(r.URL.Path, "/")
	switch {
	case path == "":
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			app.MethodNotAllowed(w, r)
			return
		}
		indexHandler(w, r)
	case path == "/mu.css":
		css, _ := assets.ReadFile("style.css")
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		fmt.Fprint(w, app.Styles()+string(css))
	case path == "/mu.js" || path == "/favicon.ico":
		app.Serve(billing.Script, copyEndpointScript).ServeHTTP(w, r)
	case path == "/session":
		SessionHandler(w, r)
	case path == "/signup":
		signupHandler(w, r)
	case path == "/verify":
		verifyHandler(w, r)
	case path == "/login":
		loginHandler(w, r)
	case path == "/logout":
		logoutHandler(w, r)
	case path == "/pricing":
		if r.Method != "GET" && r.Method != "HEAD" {
			app.MethodNotAllowed(w, r)
			return
		}
		pricingHandler(w, r)
	case path == "/tools" || path == "/services":
		toolsHandler(w, r)
	case strings.HasPrefix(path, "/tools/"):
		api.DeveloperToolPage(w, r, func(t api.Tool) string { return demo(r, t.Name) }, paymentGuide())
	case path == "/api":
		api.RESTReference(w, r, demo(r, ""))
	case path == "/endpoints" || path == "/SKILL.md":
		if r.Method != "GET" && r.Method != "HEAD" {
			app.MethodNotAllowed(w, r)
			return
		}
		if path == "/SKILL.md" {
			skillHandler(w, r)
		} else {
			endpointsHandler(w, r)
		}
	case path == "/llms.txt":
		discoveryHandler(w, r)
	case path == "/oauth/authorize":
		authorizeHandler(w, r)
	case path == "/account" || path == "/account/billing":
		accountHandler(w, r)
	case path == "/account/tokens":
		tokensHandler(w, r)
	case path == "/account/usage":
		if requireAccount(w, r) != nil {
			billing.UsageHandler(w, r)
		}
	case path == "/account/topup" || path == "/account/transfer" || path == "/stripe/checkout" || path == "/stripe/success":
		if requireAccount(w, r) != nil {
			billing.BalanceHandler(w, r)
		}
	case path == "/wallet":
		if requireAccount(w, r) != nil {
			billing.Wallet(w, r)
		}
	case path == "/wallet/export":
		if requireAccount(w, r) != nil {
			wallet.ExportHandler(w, r)
		}
	case path == "/account/convert":
		if requireAccount(w, r) != nil {
			billing.ConvertUSDC(w, r)
		}
	case path == "/account/crypto":
		if requireAccount(w, r) != nil {
			billing.CryptoHandler(w, r)
		}
	case path == "/account/subscription":
		if requireAccount(w, r) != nil {
			billing.SubscriptionHandler(w, r)
		}
	default:
		app.NotFound(w, r, "Page not found")
	}
}

func protocolHandler(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/v1") {
		api.RESTHandler(w, r)
		return
	}
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	if r.Method == http.MethodGet && !strings.Contains(r.Header.Get("Accept"), "text/html") {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		fmt.Fprintf(w, "%s MCP\n\nEndpoint: %s/mcp\nTransport: streamable-http\nMethods: initialize, tools/list, tools/call\n%s\n", x402Name(), origin.URL(r), hostPaymentDescription())
		return
	}
	api.MCPHandler(w, r)
}
func toolsHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		app.MethodNotAllowed(w, r)
		return
	}
	if !strings.Contains(r.Header.Get("Accept"), "text/html") {
		discoveryHandler(w, r)
		return
	}
	app.Respond(w, r, app.Response{Title: "Tools", HTML: `<div class="section-stack">` + stats() + api.ToolsHTML(r, cataloguePrice) + connectionHTML(r) + `</div>`})
}
func discoveryHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	base := origin.URL(r)
	fmt.Fprintf(w, "# %s\n\nTools for agents\n\n- MCP: %s/mcp\n- Tools: %s/tools\n- API: %s/api/v1/\n\n%s\n", x402Name(), base, base, base, hostPaymentDescription())
	if payment.Enabled() && origin.IsX402Host(r) && origin.Self() != "" && base != origin.Self() {
		fmt.Fprintf(w, "OpenAPI: %s/openapi.json\n", base)
		fmt.Fprintf(w, "\nPublic articles: %s/blog · RSS: %s/blog/rss.xml\nFree discovery: blog_search over MCP or POST %s/api/v1/blog/search. Article results link to their original publication.\n", origin.Self(), origin.Self(), base)
		for _, j := range jobs() {
			fmt.Fprintf(w, "- POST %s%s — %s\n", base, j.path(), j.description())
		}
		if paths := gateway.PaidRESTPaths(); len(paths) > 0 {
			fmt.Fprintf(w, "Endpoints: %s/endpoints\nAgent skill: %s/SKILL.md\n", base, base)
			fmt.Fprintln(w, "\nPaid REST tools (JSON POST). Read PAYMENT-REQUIRED on HTTP 402 for pricing and Bazaar request and response examples.")
			for _, path := range paths {
				fmt.Fprintf(w, "- POST %s%s\n", base, path)
			}
		}
	}
	if payment.Enabled() && quota.Metered(quota.OpAppPublish) {
		fmt.Fprintf(w, "\nHost HTML without a Micro account using apps_publish on MCP or POST %s/api/v1/apps/publish. Send name, html and optional description. Pay $%.2f via x402 for a durable unlisted share link. Payment does not add the app to the public catalogue. For a Micro account, use apps_create instead.\n", base, float64(quota.OperationCost(quota.OpAppPublish))/100)
	}

}

// Fetch Metadata is set by the browser and cannot be supplied by page scripts.
// Prefer its same-origin verdict to reconstructing a public URL from proxy
// headers: TLS may terminate upstream without forwarding the external scheme.
// Older clients still have to match the configured public origin when supplied.
func browserOriginAllowed(r *http.Request) bool {
	switch r.Header.Get("Sec-Fetch-Site") {
	case "same-origin":
		return true
	case "cross-site", "same-site":
		return false
	}
	submitted := r.Header.Get("Origin")
	return submitted == "" || submitted == origin.URL(r)
}
