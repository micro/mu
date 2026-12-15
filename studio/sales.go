package studio

import (
	"fmt"
	"html"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/market"
	"mu/internal/service"
	"mu/service/apps"
	"net/http"
	"strings"
)

func sales(w http.ResponseWriter, r *http.Request, owner string) {
	w.Header().Set("Cache-Control", "private, no-store")
	if r.Method == "POST" {
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		if r.ParseForm() != nil || !auth.StrictCSRF(r) {
			app.RespondError(w, 403, "Reload and try again")
			return
		}
		if market.Ready(r.Context(), owner) {
			http.Redirect(w, r, "https://dashboard.stripe.com/balance", http.StatusSeeOther)
			return
		}
		link, e := market.Connect(r.Context(), owner, app.BaseURL(r))
		if e != nil || link == "" {
			app.Error(w, r, 503, "Could not start Stripe setup. Try again from Studio sales.")
			return
		}
		http.Redirect(w, r, link, 303)
		return
	}
	if r.Method != "GET" {
		app.MethodNotAllowed(w, r)
		return
	}
	auth.SetCSRFCookie(w, r)
	report, err := market.Sales(owner)
	if err != nil {
		app.Error(w, r, 503, "Sales history is unavailable.")
		return
	}
	var b strings.Builder
	b.WriteString(tabs("sales") + `<div class="page-stack"><section class="record-card"><h2>App sales</h2>`)
	fmt.Fprintf(&b, `<p>%d purchases · %s gross · %s after Micro’s fee, before Stripe fees</p>`, report.Count, market.USD(report.Gross), market.USD(report.Gross-report.Fees))
	if market.PlatformOwner(owner) {
		if market.PlatformEnabled() {
			b.WriteString(`<p>Micro receives payments directly through Stripe. No marketplace fee applies.</p><a href="/studio?view=apps">Choose an app to publish</a>`)
		} else {
			b.WriteString("<p>Configure Stripe Checkout and the billing webhook to accept payments.</p>")
		}
	} else if market.Enabled() {
		seller, err := market.Seller(owner)
		if err != nil {
			b.WriteString("<p>Stripe details unavailable. Try again later.</p>")
		} else {
			label := "Set up payouts with Stripe"
			if seller != "" {
				label = "Check payout setup"
				b.WriteString(`<p><a href="https://dashboard.stripe.com/balance">Manage payouts and refunds in Stripe</a> · <a href="/studio?view=apps">Choose an app to publish</a></p>`)
			}
			b.WriteString(`<p>Stripe handles processing and bank payouts. Micro takes 10% of each sale.</p><form method="post" class="form record-editor">` + app.CSRFField(auth.CSRFToken(r)) + `<button>` + label + `</button></form>`)
		}
	} else {
		b.WriteString("<p>You can earn Micro credits by offering an hour of access. Cash payouts are currently unavailable.</p>")
	}
	b.WriteString(`</section><section class="record-card"><h2>Recent sales</h2>`)
	if len(report.Recent) == 0 {
		b.WriteString("<p>Your first purchase will appear here.</p>")
	}
	for _, s := range report.Recent {
		fmt.Fprintf(&b, `<div class="list-row"><div class="grow"><strong>%s</strong><div class="text-muted">%s · %s</div></div><span>%s</span></div>`, html.EscapeString(s.Title), s.Date.Format("2 Jan 2006"), html.EscapeString(s.Status), market.USD(s.Amount))
	}
	b.WriteString(`</section><section class="record-card"><h2>App activity</h2><p>Credits earned from timed access stay in your Micro balance.</p>`)
	var saved apps.CollectionResponse
	if err := (apps.Server{}).Collection(service.WithAccount(r.Context(), owner), &apps.CollectionRequest{}, &saved); err == nil {
		for _, a := range saved.Items {
			fmt.Fprintf(&b, `<div class="list-row"><div class="grow"><a href="/apps/%s/share">%s</a><div class="text-muted">%d launches · %d credits earned</div></div><span>%s</span></div>`, a.Slug, html.EscapeString(a.Name), a.Launches, a.Earnings, html.EscapeString(a.Pricing))
		}
	}
	b.WriteString("</section></div>")
	app.Respond(w, r, app.Response{Title: "Studio", BodyClass: "studio-page", HTML: b.String()})
}
