package apps

import (
	"fmt"
	"html"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/market"
	"mu/internal/quota"
	"mu/x402/payment"
	"net/http"
	"strconv"
	"strings"
)

func (a *App) paid() bool { return a.Price > 0 || a.Cents > 0 }
func (a *App) priceLabel() string {
	if a.Cents > 0 {
		return market.USD(a.Cents) + " once"
	}
	if a.Price > 0 {
		return fmt.Sprintf("%d credits/hour", a.Price)
	}
	if a.offersItems() {
		return "Free with paid items"
	}
	return "Free"
}

// Server composition supplies the same paid periods as monthly billing.
var AppBundle func(string) bool
var AppPlansAvailable func() bool

func (a *App) bundleEligible() bool {
	return a.ID != "" && a.paid() && catalogueVisible(a) && market.PlatformOwner(a.AuthorID)
}

func (a *App) bundleAccess(buyer string) bool {
	return buyer != "" && AppBundle != nil && a.bundleEligible() && AppBundle(buyer)
}

// Keep the checkout price independent of personalised display labels.
func listingPrice(buyer string) func(*App) string {
	checked, included := false, false
	return func(a *App) string {
		if !checked && buyer != "" && AppBundle != nil && a.bundleEligible() {
			included = AppBundle(buyer)
			checked = true
		}
		return a.displayPrice(included)
	}
}

func (a *App) displayPrice(included bool) string {
	if a.bundleEligible() {
		if included {
			return "Included in your plan"
		}
		if AppPlansAvailable != nil && AppPlansAvailable() {
			return a.priceLabel() + " or monthly plan"
		}
	}
	return a.priceLabel()
}

func access(a *App, buyer string) bool {
	if !a.paid() || buyer == a.AuthorID && buyer != "" {
		return true
	}
	if buyer == "" || a.ID == "" {
		return false
	}
	if a.bundleAccess(buyer) || market.Owns(a.ID, a.AuthorID, buyer) {
		return true
	}
	if a.Cents > 0 {
		return false
	}
	if ChargeUse == nil {
		return false
	}
	_, err := ChargeUse(buyer, a.AuthorID, a.Slug, a.ID, a.Price, false)
	return err == nil
}
func buy(w http.ResponseWriter, r *http.Request, slug string) {
	w.Header().Set("Cache-Control", "private, no-store")
	if r.Method != "POST" {
		app.MethodNotAllowed(w, r)
		return
	}
	_, u, err := auth.RequireSession(r)
	if err != nil {
		app.RedirectToLogin(w, r)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if r.ParseForm() != nil || !auth.StrictCSRF(r) {
		app.RespondError(w, 403, "Reload and try again")
		return
	}
	mutex.RLock()
	p := apps[slug]
	if !catalogueVisible(p) || p.ID == "" || !p.paid() || p.ID != r.PostFormValue("id") || p.priceLabel() != r.PostFormValue("price") {
		mutex.RUnlock()
		app.RespondError(w, 409, "Listing changed. Review the current price.")
		return
	}
	a := *p
	mutex.RUnlock()
	back := "/apps/" + shareSlug(slug)
	if access(&a, u.ID) {
		http.Redirect(w, r, back, 303)
		return
	}
	if a.Cents > 0 {
		link, e := market.Checkout(r.Context(), market.Item{ID: a.ID, HTML: a.RenderHTML(), Title: a.Name, Owner: a.AuthorID, Cents: a.Cents, URL: app.BaseURL(r) + back}, u.ID)
		if e != nil || link == "" {
			app.Error(w, r, 503, "Checkout unavailable. If you paid, reopen the app to check access.")
			return
		}
		http.Redirect(w, r, link, 303)
		return
	}
	if ChargeUse == nil {
		app.Error(w, r, 503, "Credits unavailable")
		return
	}
	fresh, err := ChargeUse(u.ID, a.AuthorID, slug, a.ID, a.Price, true)
	if err != nil {
		app.Error(w, r, 402, "Payment failed. Check your credit balance.")
		return
	}
	if fresh {
		mutex.Lock()
		p.Earnings += a.Price
		mutex.Unlock()
		save()
	}
	http.Redirect(w, r, back, 303)
}

func paywall(w http.ResponseWriter, r *http.Request, a *App) bool {
	_, u := auth.TrySession(r)
	buyer := ""
	if u != nil {
		buyer = u.ID
	}
	if a.Cents > 0 {
		market.ConfirmReturn(r.Context(), r.URL.Query().Get("purchase"), a.ID, a.AuthorID, buyer)
	}
	if access(a, buyer) {
		return false
	}
	if allowed, handled := walletAccess(w, r, a, payment.VerifyAndSettle); allowed || handled {
		return handled
	}
	if r.URL.Query().Has("raw") || r.URL.Query().Has("widget") {
		http.Error(w, "Purchase required", 402)
		return true
	}
	body := `<section class="record-card"><h2>` + html.EscapeString(a.Name) + `</h2><p>By ` + html.EscapeString(a.Author) + `</p><p>` + html.EscapeString(a.Description) + `</p><p>AI and paid services may use additional credits.</p>`
	if a.bundleEligible() && AppPlansAvailable != nil && AppPlansAvailable() {
		body += `<p><a href="/account#subscription">Monthly plans</a> include unlimited use of this app on your devices. A <a href="/groups">group plan</a> covers all its members. You can also buy access separately.</p>`
	}
	if a.Price > 0 && a.Cents == 0 {
		body += `<p>One payment gives you 60 minutes of access. Reopening the app during that hour is free. The pass does not renew automatically.</p>`
	}
	if a.Cents > 0 {
		body += `<p>One payment unlocks this app for your account. Already paid? <a href="/apps/` + shareSlug(a.Slug) + `">Check access</a>.</p>`
	}
	if u == nil {
		body += `<a class="btn" href="/login?redirect=/apps/` + shareSlug(a.Slug) + `">Sign in to buy · ` + a.priceLabel() + `</a>`
	} else if a.Cents > 0 && !market.Available(a.AuthorID) {
		body += "<p>Checkout is currently unavailable.</p>"
	} else if a.Cents == 0 && quota.Balance != nil && quota.BalanceOf(buyer) < a.Price {
		body += `<p>You need more credits for this pass.</p><a class="btn" href="/account/topup?app=` + shareSlug(a.Slug) + `">Add credits · ` + a.priceLabel() + `</a>`
	} else {
		auth.SetCSRFCookie(w, r)
		body += `<form method="post" action="/apps/` + a.Slug + `/buy">` + app.CSRFField(auth.CSRFToken(r)) + `<input type="hidden" name="id" value="` + html.EscapeString(a.ID) + `"><input type="hidden" name="price" value="` + a.priceLabel() + `"><button>Buy · ` + a.priceLabel() + `</button></form>`
	}
	app.Respond(w, r, app.Response{Title: a.Name, HTML: body + "</section>"})
	return true
}

func dollars(s string) (int, bool) {
	whole, frac, _ := strings.Cut(s, ".")
	if len(whole) < 1 || len(whole) > 2 || len(frac) > 2 || strings.Trim(whole+frac, "0123456789") != "" {
		return 0, false
	}
	n, e := strconv.Atoi(whole + (frac + "00")[:2])
	return n, e == nil && n >= 100 && n <= 9999
}
func pricingFields(a *App) string {
	if a.Official || a.Installation != nil || a.ForkedFrom != "" {
		return ""
	}
	checked := func(ok bool) string {
		if ok {
			return " checked"
		}
		return ""
	}
	price := a.Cents
	if price == 0 {
		price = 499
	}
	credits := a.Price
	if credits == 0 {
		credits = 10
	}
	out := `<fieldset><legend>App access</legend><label><input type="radio" name="pricing" value="free"` + checked(!a.paid()) + `><span>Free to open</span></label>`
	if market.PlatformOwner(a.AuthorID) && (market.PlatformEnabled() || a.Cents > 0) {
		out += `<label><input type="radio" name="pricing" value="once"` + checked(a.Cents > 0) + `><span>Buy once · USD</span></label><div data-price-option="once"><label>Price in USD<input name="usd" inputmode="decimal" value="` + market.USD(price)[1:] + `"></label><p>Set a price from $1 to $99.99. The buyer pays once. Stripe deducts processing fees from Micro’s proceeds. No marketplace commission applies.</p></div>`
	} else if market.Available(a.AuthorID) || a.Cents > 0 {
		out += `<label><input type="radio" name="pricing" value="once"` + checked(a.Cents > 0) + `><span>Buy once · USD</span></label><div data-price-option="once"><label>Price in USD<input name="usd" inputmode="decimal" value="` + market.USD(price)[1:] + `"></label><p><span data-estimate>At ` + market.USD(price) + ` you receive ` + market.USD(price-market.Fee(price)) + ` before Stripe fees.</span> Micro keeps 10%. Stripe deducts processing fees from your share. <a href="/studio?view=payments">Set up payouts</a></p></div>`
	}
	return out + `<label><input type="radio" name="pricing" value="hour"` + checked(a.Price > 0) + `><span>One-hour pass · credits</span></label><div data-price-option="hour"><label>Price in Micro credits<input name="credits" inputmode="numeric" value="` + strconv.Itoa(credits) + `"></label><p>One payment covers the whole app for 60 minutes. No automatic renewal. You keep all credits to spend on Micro.</p></div></fieldset>`
}

// PurchasedHTML keeps the original available even if a creator retires a listing.
func PurchasedHTML(buyer string) string {
	list, e := market.Purchases(buyer)
	if e != nil {
		return "<p>Purchases unavailable.</p>"
	}
	if len(list) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(`<section class="record-card"><h2>Purchased apps</h2><p>The original copy runs without connected services.</p>`)
	mutex.RLock()
	defer mutex.RUnlock()
	for _, p := range list {
		b.WriteString(`<div class="list-row"><strong class="grow">` + html.EscapeString(p.Title) + `</strong>`)
		for _, a := range apps {
			if a.Public && a.ID == p.App && a.AuthorID == p.Owner {
				b.WriteString(`<a href="/apps/` + shareSlugLocked(a.Slug) + `">Open</a>`)
				break
			}
		}
		b.WriteString(`<a href="/studio?view=original&amp;order=` + p.ID + `">Original</a></div>`)
	}
	return b.String() + "</section>"
}

func Original(w http.ResponseWriter, r *http.Request, buyer string) {
	doc, e := market.Original(buyer, r.URL.Query().Get("order"))
	if e != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", strings.Replace(sandboxCSP, "sandbox allow-scripts allow-forms allow-popups allow-modals", "sandbox allow-scripts", 1))
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Write([]byte(doc))
}
