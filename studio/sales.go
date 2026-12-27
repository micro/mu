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
			app.Error(w, r, 503, "Could not start Stripe setup. Try again from Studio Publish.")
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
	payments := r.URL.Query().Get("view") == "payments" || r.URL.Query().Get("tab") == "payments"
	var b strings.Builder
	b.WriteString(app.PageControls("", tabs("sales"), appActions("sales")))
	b.WriteString(apps.PublishTabs("/studio?view=sales", payments))
	b.WriteString(`<div class="page-stack"><section class="record-card">`)
	if payments {
		b.WriteString(`<h2>App pricing</h2><p>Choose an app to manage prices and paid items.</p>`)
	} else {
		b.WriteString(`<h2>Publish apps</h2><p>Choose an app to manage who can open it.</p>`)
	}
	var saved apps.CollectionResponse
	if err := (apps.Server{}).Collection(service.WithAccount(r.Context(), owner), &apps.CollectionRequest{}, &saved); err != nil {
		b.WriteString(`<p>Your apps are unavailable. Try refreshing this page.</p>`)
	} else if len(saved.Items) == 0 {
		b.WriteString(`<p><a href="/studio?view=new-app">Build an app</a> to publish it.</p>`)
	} else {
		for _, a := range saved.Items {
			link, action, detail := "/apps/"+a.Slug+"/share", "Manage sharing", fmt.Sprintf("%s · %d launches", a.Visibility, a.Launches)
			if payments {
				link += "?view=payments"
				action = "Manage pricing"
				detail = fmt.Sprintf("%s · %d credits earned", a.Pricing, a.Earnings)
			}
			fmt.Fprintf(&b, `<div class="list-row"><div class="grow"><a href="%s">%s</a><div class="text-muted">%s</div></div><a href="%s">%s</a></div>`, html.EscapeString(link), html.EscapeString(a.Name), html.EscapeString(detail), html.EscapeString(link), action)
		}
	}
	if !payments {
		b.WriteString("</section></div>")
		app.Respond(w, r, app.Response{Title: "Studio", BodyClass: "studio-page", HTML: b.String()})
		return
	}
	report, err := market.Sales(owner)
	if err != nil {
		app.Error(w, r, 503, "Sales history is unavailable.")
		return
	}
	b.WriteString(`</section><section class="record-card"><h2>Sales and payouts</h2>`)
	platform := market.PlatformOwner(owner)
	if platform {
		fmt.Fprintf(&b, `<p>%d purchases · %s gross before Stripe fees</p>`, report.Count, market.USD(report.Gross))
	} else {
		fmt.Fprintf(&b, `<p>%d purchases · %s gross · %s after Micro’s fee, before Stripe fees</p>`, report.Count, market.USD(report.Gross), market.USD(report.Gross-report.Fees))
	}
	if platform {
		if market.PlatformEnabled() {
			b.WriteString(`<p>This account sells on behalf of Micro. Payments go to Micro’s Stripe account. Stripe processing fees still apply, but Micro doesn’t deduct its usual 10% commission.</p><a href="/studio?type=apps">Go to Apps</a>`)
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
				b.WriteString(`<p><a href="https://dashboard.stripe.com/balance">Manage payouts and refunds in Stripe</a> · <a href="/studio?type=apps">Go to Apps</a></p>`)
			}
			b.WriteString(`<p>For card sales, Micro takes 10% and Stripe deducts processing fees from your share. In-app credit payments stay in your Micro balance.</p><form method="post" class="form record-editor">` + app.CSRFField(auth.CSRFToken(r)) + `<button>` + label + `</button></form>`)
		}
	} else {
		b.WriteString("<p>Cash payouts are not yet enabled on this server. You can still publish apps for free or earn Micro credits from paid items and timed access.</p>")
	}
	b.WriteString(`</section><section class="record-card"><h2>Recent sales</h2>`)
	if len(report.Recent) == 0 {
		b.WriteString("<p>Your first purchase will appear here.</p>")
	}
	for _, s := range report.Recent {
		fmt.Fprintf(&b, `<div class="list-row"><div class="grow"><strong>%s</strong><div class="text-muted">%s · %s</div></div><span>%s</span></div>`, html.EscapeString(s.Title), s.Date.Format("2 Jan 2006"), html.EscapeString(s.Status), market.USD(s.Amount))
	}
	b.WriteString(`<p>Credits earned from paid items and timed access stay in your Micro balance.</p>`)
	b.WriteString("</section></div>")
	app.Respond(w, r, app.Response{Title: "Studio", BodyClass: "studio-page", HTML: b.String()})
}
