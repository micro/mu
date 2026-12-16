package studio

import (
	"crypto/sha256"
	"fmt"
	"html"
	"net/http"
	"net/mail"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"mu/internal/abuse"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/market"
	"mu/internal/origin"
	"mu/service/apps"
)

const requestPath = "/studio?view=request"
const queuePath = "/studio?view=queue"
const buildCents = 9900

func hosted(r *http.Request) bool {
	u, err := url.Parse(origin.URL(r))
	return err == nil && strings.EqualFold(u.Hostname(), "micro.mu") && !origin.IsX402Host(r)
}
func requestLink(r *http.Request) string {
	if !hosted(r) {
		return ""
	}
	return `<a class="btn btn-secondary" href="` + requestPath + `">Request an app</a>`
}
func requestCard(r *http.Request, admin bool) string {
	if !hosted(r) {
		return ""
	}
	links := requestLink(r)
	if admin {
		links += `<a href="` + queuePath + `">Development queue</a>`
	}
	return `<section class="record-card"><h2>Want us to build it?</h2><p>Get a custom single-page web app for $99, including a review and one revision.</p><div class="form-actions">` + links + `</div></section>`
}

func requests(w http.ResponseWriter, r *http.Request, view string) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	if !hosted(r) {
		http.NotFound(w, r)
		return
	}
	if r.Method != "GET" && r.Method != "POST" {
		app.MethodNotAllowed(w, r)
		return
	}
	if r.Method == "POST" {
		limit := int64(48 << 10)
		if view == "queue" {
			limit = 1 << 20
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		// The shell's no-referrer policy gives native POSTs a null Origin.
		same := origin.SameOrigin(r) || (r.Header.Get("Origin") == "null" && r.Header.Get("Sec-Fetch-Site") == "same-origin")
		if r.ParseForm() != nil || !same || !auth.StrictCSRF(r) {
			app.Forbidden(w, r, "Reload Studio and try again.")
			return
		}
	}
	auth.SetCSRFCookie(w, r)
	if view == "queue" {
		queue(w, r)
		return
	}
	_, acc := auth.TrySession(r)
	email, buyer := "", ""
	if acc != nil {
		buyer = acc.ID
		email = acc.Email
	}
	// A guest's order number alone never grants access to a private draft.
	const cookie = "__Host-studio-guest"
	var guest string
	if c, err := r.Cookie(cookie); err == nil && uuid.Validate(c.Value) == nil {
		guest = c.Value
	} else if r.Method == "GET" && buyer == "" {
		guest = uuid.NewString()
		http.SetCookie(w, &http.Cookie{Name: cookie, Value: guest, Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, Path: "/", MaxAge: 180 * 86400})
	}
	if guest != "" && (buyer == "" || r.URL.Query().Has("order")) {
		if id := r.URL.Query().Get("order"); id != "" && buyer != "" {
			if _, err := market.CommissionFor(id, buyer); err == nil {
				orderPage(w, r, buyer, id)
				return
			}
		}
		buyer = fmt.Sprintf("guest:%x", sha256.Sum256([]byte(guest)))
	}
	if id := r.URL.Query().Get("order"); id != "" {
		orderPage(w, r, buyer, id)
		return
	}
	if r.Method == "POST" {
		if buyer == "" {
			app.Error(w, r, 400, "Enable cookies to track your order, then reload Studio.")
			return
		}
		brief := strings.TrimSpace(r.PostForm.Get("brief"))
		email = strings.TrimSpace(r.PostForm.Get("email"))
		addr, err := mail.ParseAddress(email)
		if err != nil || addr.Address != email || len(email) > 254 || strings.ContainsAny(email, "\r\n") || brief == "" || !utf8.ValidString(brief) || utf8.RuneCountInString(brief) > 3000 || uuid.Validate(r.PostForm.Get("id")) != nil {
			app.Error(w, r, 400, "Enter a valid email address and a description of up to 3,000 characters.")
			return
		}
		if wait, err := abuse.Take("studio:checkout:"+app.ClientIP(r), 10, time.Hour); err != nil || wait > 0 {
			app.Error(w, r, 429, "Too many checkout attempts. Please try later.")
			return
		}
		c := market.Commission{ID: r.PostForm.Get("id"), Buyer: buyer, Brief: brief, Email: email, Cents: buildCents, Catalogue: r.PostForm.Get("catalogue") == "yes"}
		link, err := market.CommissionCheckout(r.Context(), c, "https://micro.mu")
		if err != nil {
			app.Error(w, r, 503, "Checkout could not open. If you already paid, check your order before trying again.")
			return
		}
		http.Redirect(w, r, link, http.StatusSeeOther)
		return
	}
	body := `<h1>Request an app</h1><p>We’ll build a single-page web app for <strong>$99 USD</strong>. One payment includes a human review, one revision and the HTML source.</p>
<p>Good for calculators, quizzes and interactive guides. This offer excludes accounts, external integrations and custom servers.</p>`
	if previous, err := market.RecentCommissions(buyer); err == nil && len(previous) > 0 {
		body += `<details><summary>Your orders</summary><ul>`
		for _, order := range previous {
			body += `<li><a href="/studio?view=request&amp;order=` + html.EscapeString(order.ID) + `">` + time.Unix(order.Paid, 0).UTC().Format("2 Jan 2006 15:04 UTC") + ` · ` + html.EscapeString(order.Stage) + `</a></li>`
		}
		body += "</ul></details>"
	}
	if acc == nil {
		body += `<p class="text-muted text-sm">Guest orders are tied to this browser. <a href="/login?redirect=%2Fstudio%3Fview%3Drequest">Sign in</a> before ordering for access across devices.</p>`
	}
	if r.URL.Query().Has("cancelled") {
		body += `<p role="status">Checkout cancelled. No work has started.</p>`
	}
	if market.PlatformEnabled() {
		body += `<form class="form page-stack" method="post" action="` + requestPath + `">` + app.CSRFField(auth.CSRFToken(r)) + `<input type="hidden" name="id" value="` + uuid.NewString() + `">
<label>What should the app do?<textarea class="form-input" rows="6" name="brief" required maxlength="3000" placeholder="I run a cleaning business. Customers should enter the number of rooms and see an estimated price."></textarea></label>
<p class="text-muted text-sm">Include the rules and examples we’ll need. Leave out passwords and personal data.</p>
<label>Contact email<input class="form-input" name="email" type="email" autocomplete="email" required maxlength="254" value="` + html.EscapeString(email) + `"></label>
<label><input type="checkbox" name="catalogue" value="yes"> Allow Micro to publish the finished app and its source in <a href="https://github.com/micro/xyz">Micro XYZ</a> under the MIT licence. Anyone can reuse it.</label>
<p class="text-muted text-sm">Optional. Your brief stays private. We’ll review your request after payment and contact you by email. If we can’t build it within this scope, we’ll refund you.</p>
<div class="form-actions"><button class="btn" type="submit">Pay $99 with Stripe</button><a href="/studio">Back to Studio</a></div></form>`
	} else {
		body += `<p>Checkout is currently unavailable. Please check back later.</p>`
	}
	showRequest(w, r, "Request an app", body)
}

func showRequest(w http.ResponseWriter, r *http.Request, title, body string) {
	content := `<div class="page-stack studio-create"><section class="record-card">` + body + `</section></div>`
	if _, a := auth.TrySession(r); a == nil {
		content = app.PublicHub("Studio", content)
	}
	app.Respond(w, r, app.Response{Title: title, HTML: content, BodyClass: "studio-page"})
}

func orderPage(w http.ResponseWriter, r *http.Request, buyer, id string) {
	c, err := market.CommissionFor(id, buyer)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	path := requestPath + "&order=" + url.QueryEscape(c.ID)
	if r.Method == "POST" {
		feedback := strings.TrimSpace(r.PostForm.Get("feedback"))
		action := r.PostForm.Get("action")
		if !(action == "accept" && feedback == "" || action == "revise" && feedback != "" && utf8.RuneCountInString(feedback) <= 1500) || market.RespondToBuild(id, buyer, feedback) != nil {
			app.Error(w, r, 409, "Refresh your order and check the current version.")
			return
		}
		http.Redirect(w, r, path, http.StatusSeeOther)
		return
	}
	if c.Delivery != "" {
		switch r.URL.Query().Get("file") {
		case "preview":
			apps.StandalonePreview(w, c.Delivery)
			return
		case "download":
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("Content-Disposition", `attachment; filename="app.html"`)
			w.Header().Set("X-Content-Type-Options", "nosniff")
			fmt.Fprint(w, c.Delivery)
			return
		}
	}
	status := map[string]string{"pending": "Waiting for confirmation from Stripe. Refresh this page shortly. Please don’t pay again.", "queued": "Payment received. Your app is in the development queue.", "building": "We’re building your app.", "review": "Your app is being reviewed by Micro.", "ready": "Your app is ready to try.", "revision": "We received your changes.", "complete": "You approved this app.", "revoked": "Work is on hold following a refund or dispute."}
	body := `<h1>Your Studio request</h1><p>` + status[c.Stage] + `</p><p>Bookmark this page in this browser to follow your order.</p><p class="text-muted text-sm">Order ` + html.EscapeString(id) + `</p>`
	if c.Delivery != "" {
		body += `<div class="form-actions"><a class="btn" href="` + path + `&amp;file=preview" target="_blank" rel="noopener">Preview app</a><a href="` + path + `&amp;file=download">Download HTML</a></div>`
	}
	if c.Stage == "ready" {
		form := `<form class="form" method="post">` + app.CSRFField(auth.CSRFToken(r))
		body += form + `<button name="action" value="accept">Approve app</button></form>`
		if c.Feedback == "" {
			body += form + `<label>What would you change?<textarea class="form-input" name="feedback" required maxlength="1500"></textarea></label><button name="action" value="revise">Request one revision</button></form>`
		}
	}
	showRequest(w, r, "Your Studio request", body)
}

// The build may come from Studio, a coding agent or a maintainer. Never
// execute an incoming brief or publish customer material automatically.
func queue(w http.ResponseWriter, r *http.Request) {
	if _, _, err := auth.RequireAdmin(r); err != nil {
		app.Forbidden(w, r, "Administrator access required")
		return
	}
	if r.Method == "POST" {
		id, action := r.PostForm.Get("id"), r.PostForm.Get("action")
		var doc string
		switch action {
		case "draft":
			doc = strings.TrimSpace(r.PostForm.Get("source"))
			if len(doc) > apps.MaxHTMLSize || !strings.Contains(strings.ToLower(doc), "</html>") || !utf8.ValidString(doc) {
				app.Error(w, r, 400, "Paste a complete HTML document up to 256 KB.")
				return
			}
		case "approve":
			var err error
			doc, err = market.ReviewSource(id)
			if err != nil || r.PostForm.Get("reviewed") != "yes" || fmt.Sprintf("%x", sha256.Sum256([]byte(doc))) != r.PostForm.Get("version") {
				app.Error(w, r, 409, "The draft changed. Review it again.")
				return
			}
		}
		if err := market.AdvanceCommission(id, action, doc); err != nil {
			app.Error(w, r, 409, "The request changed. Refresh the queue.")
			return
		}
		http.Redirect(w, r, queuePath, http.StatusSeeOther)
		return
	}
	if id := r.URL.Query().Get("preview"); id != "" {
		doc, err := market.ReviewSource(id)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		if r.URL.Query().Has("source") {
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("Content-Disposition", `attachment; filename="app.html"`)
			fmt.Fprint(w, doc)
			return
		}
		apps.StandalonePreview(w, doc)
		return
	}
	completed := r.URL.Query().Has("completed")
	orders, err := market.CommissionQueue(completed)
	if err != nil {
		app.ServerError(w, r, "Queue unavailable")
		return
	}
	var b strings.Builder
	b.WriteString(`<h1>Studio requests</h1><div class="form-actions"><a href="/studio?view=queue">In progress</a><a href="/studio?view=queue&amp;completed=1">Completed</a></div><p>Paid orders, oldest first. Review scope before starting. Refund unsupported requests in Stripe.</p>`)
	if len(orders) == 0 {
		b.WriteString(`<p>No paid requests waiting.</p>`)
	}
	for _, c := range orders {
		id := html.EscapeString(c.ID)
		source := "Private delivery only"
		if c.Catalogue {
			source = "XYZ publication allowed after approval · MIT"
		}
		b.WriteString(`<hr><h2>` + html.EscapeString(c.Email) + `</h2><p>` + c.Stage + ` · ` + market.USD(c.Cents) + ` · ` + time.Unix(c.Paid, 0).UTC().Format("2 Jan 2006 15:04 UTC") + `</p><p>` + source + `</p><p>Order ` + id + `</p><p>` + strings.ReplaceAll(html.EscapeString(c.Brief), "\n", "<br>") + `</p>`)
		if c.Feedback != "" {
			b.WriteString(`<p><strong>Revision</strong> ` + html.EscapeString(c.Feedback) + `</p>`)
		}
		b.WriteString(`<form class="form" method="post" action="` + queuePath + `">` + app.CSRFField(auth.CSRFToken(r)) + `<input type="hidden" name="id" value="` + id + `">`)
		switch c.Stage {
		case "queued", "revision":
			b.WriteString(`<button name="action" value="start">Start build</button>`)
		case "building":
			b.WriteString(`<label>Standalone HTML<textarea class="form-input" name="source" rows="5" required></textarea></label><button name="action" value="draft">Submit for review</button>`)
		case "review":
			doc, err := market.ReviewSource(c.ID)
			if err != nil {
				app.Error(w, r, 409, "Refresh the queue")
				return
			}
			b.WriteString(`<a href="` + queuePath + `&amp;preview=` + id + `" target="_blank" rel="noopener">Test draft</a><details><summary>Inspect source</summary><pre>` + html.EscapeString(doc) + `</pre></details><input type="hidden" name="version" value="` + fmt.Sprintf("%x", sha256.Sum256([]byte(doc))) + `"><label><input type="checkbox" name="reviewed" value="yes" required> I reviewed and tested this draft.</label><div class="form-actions"><button name="action" value="approve">Release to customer</button><button name="action" value="changes" formnovalidate>Return to build</button></div>`)
		case "complete":
			if c.Catalogue {
				b.WriteString(`<a href="` + queuePath + `&amp;preview=` + id + `&amp;source=1">Download approved source for XYZ</a>`)
			}
		case "ready":
			b.WriteString(`<p>Email the customer their <a href="mailto:` + html.EscapeString(url.PathEscape(c.Email)) + `?body=` + strings.ReplaceAll(url.QueryEscape("Your app is ready. Open this link in the browser you used to order: https://micro.mu"+requestPath+"&order="+c.ID), "+", "%20") + `">private review link</a>. Awaiting approval.</p>`)
		}
		b.WriteString("</form>")
	}
	showRequest(w, r, "Studio requests", b.String())
}
