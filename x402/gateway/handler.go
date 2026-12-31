package gateway

import (
	"bytes"
	"context"
	"io"
	"mu/internal/api"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/origin"
	"mu/internal/quota"
	"mu/internal/service"
	"mu/internal/usage"
	"mu/service/wallet"
	x402 "mu/x402/payment"
	"net/http"
	"strings"
)

// Handler owns credential normalization, wallet authentication and x402 settlement for both API doors.
func Handler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r = api.CredentialRequest(r)
		// MCP authorization: an unauthenticated call to a tool that needs an
		// account gets a 401 naming the resource metadata, which is how a
		// client discovers it should start an OAuth flow. The discovery
		// documents existed without this and were never fetched, so the
		// standard way of connecting quietly did not work.
		//
		// Only auth-requiring tools challenge. A blanket 401 would make news
		// and weather unreachable without an account.
		// A wallet that signed instead of paying. Verified once, here,
		// because the nonce may only be spent once — checking it again
		// deeper in would refuse the caller's own second look.
		// Two doors dispatch tools — /mcp for something choosing one, and
		// /api/v1/ for something that already knows which it wants — and
		// everything below has to happen for both. It used to say /mcp four
		// times, which is how a second door starts out unauthenticated and
		// unpriced: the handler is the easy half, and this is the half
		// nobody remembers exists.
		//
		// Read the body once. It was read twice, restored twice, and parsed
		// twice for two questions about the same tool.
		if api.ToolDispatch(r.URL.Path) {
			host := strings.TrimPrefix(strings.TrimPrefix(app.BaseURL(r), "https://"), "http://")
			r, _ = wallet.AuthenticateRequest(r, strings.TrimRight(host, "/"))

			var body []byte
			if r.Method == http.MethodPost {
				var err error
				body, err = io.ReadAll(io.LimitReader(r.Body, (1<<20)+1))
				r.Body.Close()
				if err != nil {
					app.RespondError(w, http.StatusBadRequest, "Could not read request")
					return
				}
				if len(body) > 1<<20 {
					app.RespondError(w, http.StatusRequestEntityTooLarge, "Request too large")
					return
				}
				r.Body = io.NopCloser(bytes.NewReader(body))
			}
			tool := api.RequestTool(r.URL.Path, body)

			if r.URL.Path == "/mcp" {
				r = x402.WithMCPTool(r, tool)
			}
			if x402.Enabled() && origin.IsX402Host(r) {
				// Resolve aliases before looking up the public price.
				if t, ok := api.ToolByName(tool); ok && publicPaidTool(t) {
					r = x402.WithPublicPrice(r, quota.PublicPrice(t.Name, t.WalletOp))
					if x402.HasPayment(r) {
						r = r.WithContext(app.WithRequestCosts(r.Context()))
					}
				}
			}
			if tool == "apps_preview" && !app.GuestAllowed(r) {
				app.RespondError(w, http.StatusTooManyRequests, "Preview limit reached. Try again later.")
				return
			}
			if tool == publishName {
				publishRequest(w, r, next)
				return
			}
			if api.ToolNeedsAuth(tool) {
				if _, err := auth.GetSession(r); err != nil && !x402.HasPayment(r) &&
					wallet.SignerFrom(r.Context()) == "" {
					origin := app.BaseURL(r)
					w.Header().Set("WWW-Authenticate",
						`Bearer resource_metadata="`+origin+`/.well-known/oauth-protected-resource"`)
					app.RespondError(w, http.StatusUnauthorized, "authentication required")
					return
				}
			}

			op := api.ToolWalletOp(tool)
			metered := op != "" && quota.Metered(op)
			minimum := false
			if x402.Enabled() && origin.IsX402Host(r) && !metered && tool != "" {
				if t, ok := api.ToolByName(tool); ok && publicPaidTool(t) {
					minimum = true
					r = x402.WithHostMinimum(r)
				}
			}
			if x402.Enabled() && (metered || minimum) {
				// The public origin, not r.Host: behind the proxy r.Host is
				// the loopback port, and an x402 client checks this field
				// against what it is calling.
				resource := app.BaseURL(r) + r.URL.Path
				rest := api.RESTToolName(r.URL.Path) != ""
				if rest && r.Method != http.MethodPost && (r.Method != http.MethodGet || service.ChangingTool(tool)) {
					next.ServeHTTP(w, r)
					return
				}
				if x402.HasPayment(r) {
					holder := &x402.SettleHolder{}
					ctx := context.WithValue(r.Context(), x402.X402ContextKey, true)
					ctx = context.WithValue(ctx, x402.X402SettleKey, holder)
					r = r.WithContext(ctx)
					// REST and unmetered MCP tools have no metered resolver to verify payment.
					if (rest || minimum) && origin.IsX402Host(r) {
						t, ok := api.ToolByName(tool)
						if ok && publicPaidTool(t) {
							// A session takes precedence in callerIdentity and would also bill credits.
							if _, err := auth.GetSession(r); err == nil {
								app.RespondError(w, http.StatusBadRequest, "Send either account credentials or an x402 payment")
								return
							}
							v, err := x402.Verify(r, op, resource)
							if err != nil || v.Payer() == "" {
								app.RespondError(w, 402, "Payment verification failed")
								return
							}
						}
					}
					w = x402.NewSettleWriter(w, holder)
					// Nothing is written or charged until this runs: the
					// payment settles only if the response says the work
					// succeeded, and the response is held back until then
					// because the receipt is a header and the verdict is in
					// the body.
					defer x402.Finish(w)
				} else if who, blocked, reason := payer(r, op); blocked {
					if x402.WritePaymentRequired(w, op, resource, r, reason) {
						// Count the refusal. Calls are recorded inside the
						// dispatcher, which this returns before reaching,
						// so every call turned away at the door was absent
						// from the usage figures — including the free ones
						// this gate should never have been refusing. The
						// number that would have shown the mistake could
						// not see it.
						usage.Record("mcp-refused", op, who)
						usage.RecordActivity(usage.Activity{Surface: "mcp", Operation: op, Account: who, Status: 402, Outcome: "credits or quota"})
						return
					}
					// Nothing to charge: let it through rather than
					// inventing a price. Belt and braces with Metered
					// above, so neither check alone can paywall a free
					// tool again.
				}
			}
		}

		next.ServeHTTP(w, r)
	})
}
