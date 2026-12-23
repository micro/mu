package billing

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"mu/internal/app"
	"mu/internal/auth"
)

func SubscriptionSummary(r *http.Request, acc *auth.Account) string {
	subscriptionMu.Lock()
	s := subscriptions[acc.ID]
	subscriptionMu.Unlock()
	if s.AccountCreated != strconv.FormatInt(acc.Created.UnixNano(), 10) {
		s = subscription{}
	}
	selected := r.URL.Query().Get("plan")
	if selected != "starter" {
		selected = "pro"
	}
	plan, enabled := SubscriptionPlan(selected)
	currentName := "Pro"
	if normalizedTier(s.Tier) == "starter" {
		currentName = "Starter"
	}
	if acc.Admin && s.ID == "" {
		return app.SectionID("subscription", "Plan", `<p><strong>Admin</strong> · No usage charges for this account.</p>`)
	}
	if !enabled && s.ID == "" {
		return ""
	}
	if acc.Agent && s.ID == "" {
		return app.SectionID("subscription", "Plan", `<p>Included · no usage charges for this account.</p>`)
	}
	csrf := app.CSRFField(auth.CSRFToken(r))
	form := func(action, label string) string {
		confirm := ""
		if action == "cancel" {
			confirm = ` data-confirm="Cancel subscription renewal? Your paid allowance remains until the period ends."`
		}
		if action == "resume" {
			confirm = ` data-confirm="Resume subscription at ` + Money(s.Cents) + ` per month?"`
		}
		return `<form method="POST" action="/account/subscription"` + confirm + `>` + csrf + `<input type="hidden" name="tier" value="` + selected + `"><input type="hidden" name="action" value="` + action + `"><button class="btn" type="submit">` + label + `</button></form>`
	}
	allowance := Monthly(acc.ID)
	body := `<p><strong>No monthly plan</strong></p><p>Activate your assistant with a plan, or add prepaid credit for personal chat and tools.</p>`
	if allowance.Credits > 0 {
		body = `<p><strong>` + currentName + `</strong> · ` + Money(s.Cents) + `/month</p><p>` + thousands(allowance.Remaining) + ` / ` + thousands(allowance.Credits) + ` credits remaining</p>`
	}
	ongoing := s.ID != "" && s.Status != "canceled" && s.Status != "incomplete_expired"
	if ongoing {
		switch {
		case s.CancelAtEnd:
			body += `<p>Ends ` + time.Unix(s.PeriodEnd, 0).UTC().Format("2 Jan 2006") + `.</p>`
		case s.Status == "past_due" || s.Status == "unpaid" || s.Status == "incomplete":
			body += `<p>Payment required to renew your subscription.</p>`
		case allowance.Credits > 0:
			body += `<p>Renews ` + allowance.EndsAt.Format("2 Jan 2006") + `.</p>`
		default:
			body += `<p>Your subscription payment is being confirmed.</p>`
		}
		body += `<div class="form-actions">`
		if strings.HasPrefix(s.PaymentURL, "https://invoice.stripe.com/") {
			body += `<a class="btn" href="` + htmlEsc(s.PaymentURL) + `">Pay invoice</a>`
		}
		if s.Customer != "" {
			body += form("manage", "Payment details")
		}
		if s.CancelAtEnd {
			body += form("resume", "Resume subscription")
		} else {
			body += form("cancel", "Cancel renewal")
		}
		body += `</div>`
	} else if enabled {
		if allowance.Credits > 0 {
			body += `<p>Ends ` + allowance.EndsAt.Format("2 Jan 2006") + `.</p>`
		}
		body += `<p>` + plan.Name + ` · ` + Money(plan.Cents) + `/month · ` + thousands(plan.Credits) + ` monthly credits</p>`
		label := "Get " + plan.Name
		if r.URL.Query().Get("plan") == selected {
			label = "Continue to payment"
		}
		body += `<div class="form-actions"><a href="/account?plan=starter#subscription">Starter</a><a href="/account?plan=pro#subscription">Pro</a></div><div class="form-actions">` + form("subscribe", label)
		if s.ID != "" && s.Customer != "" {
			body += form("manage", "Payment details")
		}
		body += `</div>`
	}
	if enabled {
		body += `<p>Open <a href="/apps?pricing=included">included apps</a> as often as you like on your devices. AI, paid tools and in-app purchases are separate.</p><p class="text-sm text-muted">Monthly credits expire at renewal. Cancel any time.</p>`
	}
	return app.SectionID("subscription", "Plan", body)
}

// SubscriptionHandler owns checkout return and explicit authenticated billing
// mutations. It adds no account tab or separate billing dashboard.
func SubscriptionHandler(w http.ResponseWriter, r *http.Request) {
	_, acc, err := auth.RequireSession(r)
	if err != nil {
		app.RedirectToLogin(w, r)
		return
	}
	acc, back, err := subscriptionActor(r, acc)
	if err != nil {
		app.NotFound(w, r, "Group not found")
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	if r.Method == http.MethodGet {
		id := r.URL.Query().Get("session_id")
		if id == "" {
			http.Redirect(w, r, back, http.StatusSeeOther)
			return
		}
		subscriptionMu.Lock()
		if subscriptions[acc.ID].CheckoutID != id {
			subscriptionMu.Unlock()
			http.Error(w, "Checkout not found", http.StatusNotFound)
			return
		}
		var session subscriptionCheckout
		err = stripeRequest(r.Context(), "GET", "checkout/sessions/"+url.PathEscape(id), nil, "", &session)
		if err == nil && (session.Mode != "subscription" || session.Metadata["plan"] != planMarker || session.Metadata["user_id"] != acc.ID) {
			err = errors.New("checkout belongs to another account")
		}
		if err == nil && session.Status == "complete" {
			err = reconcileSubscription(r.Context(), session.Subscription, acc.ID)
		}
		subscriptionMu.Unlock()
		if err != nil {
			http.Error(w, "Payment could not be confirmed yet. Please try again.", http.StatusServiceUnavailable)
			return
		}
		http.Redirect(w, r, back, http.StatusSeeOther)
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	if !auth.StrictCSRF(r) {
		http.Error(w, "invalid CSRF token", http.StatusForbidden)
		return
	}
	switch r.PostForm.Get("action") {
	case "subscribe":
		if r.PostForm.Get("tier") == "" {
			r.PostForm.Set("tier", "pro")
		}
		destination, err := startSubscription(r.Context(), acc, app.BaseURL(r), r.PostForm.Get("tier"))
		if err != nil {
			app.Log("stripe", "subscription checkout: %v", err)
			message := "Checkout is temporarily unavailable. Please try again."
			if errors.Is(err, errSubscriptionWebhook) {
				message = "Subscription payment setup needs attention. Please contact support."
			}
			var failure *stripeAPIError
			if errors.As(err, &failure) && failure.Status >= 400 && failure.Status < 500 && failure.Status != 429 {
				message = "Subscription payment setup needs attention. Please contact support."
			}
			body := app.Problem(message)
			if failure != nil && failure.RequestID != "" {
				body += `<p>Payment reference: <code>` + htmlEsc(failure.RequestID) + `</code></p>`
			}
			body += `<div class="form-actions"><a href="/account#subscription">Back to Account</a>Contact the instance operator for help.</div>`
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusServiceUnavailable)
			app.Respond(w, r, app.Response{Title: "Checkout unavailable", HTML: body})
			return
		}
		http.Redirect(w, r, destination, http.StatusSeeOther)
	case "manage":
		destination, err := subscriptionPortal(r.Context(), acc, app.BaseURL(r), back)
		if err != nil {
			app.Log("stripe", "payment details: %v", err)
			http.Error(w, "Payment details are unavailable. Please try again.", http.StatusServiceUnavailable)
			return
		}
		http.Redirect(w, r, destination, http.StatusSeeOther)
	case "cancel", "resume":
		subscriptionMu.Lock()
		s := subscriptions[acc.ID]
		if subscriptionsLoadError != nil || s.ID == "" || s.AccountCreated != strconv.FormatInt(acc.Created.UnixNano(), 10) {
			err = errors.New("subscription unavailable")
		} else {
			var remote stripeSubscription
			err = stripeRequest(r.Context(), "POST", "subscriptions/"+url.PathEscape(s.ID), url.Values{"cancel_at_period_end": {strconv.FormatBool(r.PostForm.Get("action") == "cancel")}}, "", &remote)
			if err == nil {
				err = reconcileSubscription(r.Context(), s.ID, acc.ID)
			}
		}
		subscriptionMu.Unlock()
		if err != nil {
			http.Error(w, "Plan change could not be confirmed. Please try again.", http.StatusServiceUnavailable)
			return
		}
		http.Redirect(w, r, back, http.StatusSeeOther)
	default:
		http.Error(w, "unknown action", http.StatusBadRequest)
	}
}

// MonthlyPricingHTML uses the same configuration as Checkout, without claiming
// that an unconfigured plan is available for purchase.
func MonthlyPricingHTML(r *http.Request) string {
	var b strings.Builder
	for _, tier := range []string{"starter", "pro"} {
		p, ok := SubscriptionPlan(tier)
		if !ok {
			continue
		}
		destination, label := "/account?plan="+tier+"#subscription", "Get "+p.Name
		if _, acc, err := auth.RequireSession(r); err != nil {
			destination = "/signup?redirect=" + url.QueryEscape(destination)
		} else if Monthly(acc.ID).Credits > 0 {
			destination, label = "/account#subscription", "Your plan"
		}
		benefits := `<li>Unlimited use of <a href="/apps?pricing=included">included Micro apps</a> across devices.</li><li>Daily morning brief included.</li>`
		if tier == "pro" {
			benefits += `<li>Optional daily plan included.</li><li>Optional Evening Digest with topic selection.</li>`
		}
		intro := "For everyday help from Micro and a personalised morning brief."
		if tier == "pro" {
			intro = "For frequent use, with more credits, daily planning and evening updates."
		}
		b.WriteString(`<section class="card plan-card"><h2>` + p.Name + `</h2><p class="plan-price"><strong>` + Money(p.Cents) + `/month</strong></p><p>` + intro + `</p><ul class="plan-benefits"><li>` + thousands(p.Credits) + ` credits each month.</li>` + benefits + `<li>Top up whenever you need more usage.</li></ul><p class="text-sm text-muted">Monthly credits expire at renewal.</p><div class="form-actions"><a class="btn" href="` + htmlEsc(destination) + `">` + label + `</a></div></section>`)
	}
	return b.String()
}
