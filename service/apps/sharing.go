package apps

import (
	"context"
	"fmt"
	"html"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/flag"
	"mu/internal/market"
	"mu/internal/model"
	"mu/internal/service"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

func publicationNotice(a *App, admin bool) string {
	status := a.visibilityLabel()
	message := "This app is hidden from public view."
	if status == "Pending review" {
		message = "This server uses Modbot to review public apps. A server administrator can also approve this version. Until approval, only you can preview it."
	}
	links := `<a href="/apps/` + html.EscapeString(a.Slug) + `">Preview app</a>`
	if admin {
		links += `<a href="/studio?view=review">Review in Studio</a><a href="/admin/flagged?reference=` + url.QueryEscape(a.Slug) + `">Review in Modbot</a>`
	}
	return `<section class="record-card section-body"><strong>` + html.EscapeString(status) + `</strong><p>` + message + `</p><div class="form-actions">` + links + `</div></section>`
}

// PublishTabs keeps the same default and order in Studio and the app editor.
func PublishTabs(base string, payments bool) string {
	active := "share"
	if payments {
		active = "payments"
	}
	paymentURL := base + "?view=payments"
	if base == "/studio?view=sales" {
		paymentURL = "/studio?view=payments"
	}
	return app.ViewNavigation("Publish settings", active, []app.ViewLink{
		{Key: "share", Label: "Settings", URL: base},
		{Key: "payments", Label: "Payments", URL: paymentURL},
	}, false)
}

// handleShare is an owner-only website setting, not an account grant.
func handleShare(w http.ResponseWriter, r *http.Request, slug string) {
	w.Header().Set("Cache-Control", "private, no-store")
	_, acc, err := auth.RequireSession(r)
	if err != nil {
		app.RedirectToLogin(w, r)
		return
	}
	a := GetApp(slug)
	if a == nil || a.AuthorID != acc.ID {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		app.MethodNotAllowed(w, r)
		return
	}
	payments := app.SelectedView(r) == "payments"
	base := "/apps/" + url.PathEscape(slug) + "/share"
	if r.Method == http.MethodPost {
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		if err := r.ParseForm(); err != nil {
			app.RespondError(w, 400, "Invalid sharing settings")
			return
		}
		if !auth.StrictCSRF(r) {
			app.RespondError(w, 403, "Reload and try again")
			return
		}
		if !payments {
			visibility := r.PostFormValue("visibility")
			if visibility == "public" && !a.Public && a.Cents > 0 && !market.Ready(r.Context(), acc.ID) {
				app.Error(w, r, 400, "Set up Stripe payouts in Studio → Publish → Payments before selling an app.")
				return
			}
			if err := setVisibility(acc.ID, slug, visibility); err != nil {
				app.RespondError(w, 400, err.Error())
				return
			}
			http.Redirect(w, r, base, http.StatusSeeOther)
			return
		}
		cents, credits := 0, 0
		switch r.PostFormValue("pricing") {
		case "free":
			cents, credits = 0, 0
		case "hour":
			price, e := strconv.Atoi(r.PostFormValue("credits"))
			if e != nil || price < 1 || price > 1000 {
				app.RespondError(w, 400, "Choose 1–1000 credits per hour")
				return
			}
			cents, credits = 0, price
		case "once":
			price, ok := dollars(r.PostFormValue("usd"))
			if !ok {
				app.RespondError(w, 400, "Choose a price from $1 to $99.99")
				return
			}
			cents, credits = price, 0
			if cents != a.Cents && !market.Ready(r.Context(), acc.ID) {
				app.Error(w, r, 400, "Set up Stripe payouts in Studio → Publish → Payments before selling an app.")
				return
			}
		default:
			app.RespondError(w, 400, "Choose a price")
			return
		}
		if err := publish(acc.ID, slug, "", cents, credits); err != nil {
			app.RespondError(w, 400, err.Error())
			return
		}

		http.Redirect(w, r, base+"?view=payments", http.StatusSeeOther)
		return
	}
	auth.SetCSRFCookie(w, r)
	body := `<div class="page-stack app-sharing">` + PublishTabs(base, payments)
	if payments {
		body += paymentSettings(a, r)
	} else {
		visibility := "private"
		if a.Unlisted {
			visibility = "unlisted"
		}
		if a.Public {
			visibility = "public"
		}
		if visibility == "public" && !catalogueVisible(a) {
			body += publicationNotice(a, acc.Admin)
		} else if visibility != "private" {
			body += `<section class="record-card"><div class="form-actions"><a data-app-share-link href="/apps/` + html.EscapeString(shareSlug(slug)) + `">Open shared app</a><button type="button" data-app-copy-link>Copy link</button></div><p data-app-share-status role="status"></p></section>`
		}
		publicAction := "Publish app"
		publicDescription := "Listed in Apps and your public collection."
		if model.ModerationEnabled() && !curatedPublication(a) {
			publicAction = "Submit for review"
			publicDescription = "Modbot or a server administrator must approve this version before it appears in Apps and your public collection."
		}
		body += `<form method="POST" class="form record-editor">` + app.CSRFField(auth.CSRFToken(r)) + `<fieldset><legend>Who can use this app?</legend>`
		for _, o := range [][3]string{
			{"private", "Private", "Only you can open the app."},
			{"unlisted", "Unlisted", "Anyone with the link can open it and forward the link."},
			{"public", "Public", publicDescription},
		} {
			checked := ""
			if visibility == o[0] {
				checked = " checked"
			}
			body += fmt.Sprintf(`<label><input type="radio" name="visibility" value="%s"%s><span><strong>%s</strong><span class="text-muted">%s</span></span></label>`, o[0], checked, o[1], o[2])
		}
		body += `</fieldset><div class="form-actions"><button type="submit" data-current="` + visibility + `" data-public-action="` + publicAction + `">Save changes</button><a href="/studio?view=sales">Back to Publish</a></div></form>`
		body += `<p class="text-muted">Sharing keeps your account, conversations and credits private. Some features require sign-in. Making an app private stops new visits. Buyers keep the original version in Studio.</p>
<a href="/apps?author=` + url.QueryEscape(acc.ID) + `">Your public app collection</a>`
	}
	body += "</div>"
	app.Respond(w, r, app.Response{Title: "Publish " + a.Name, HTML: app.EditorPage("/apps/"+slug, "Back to app", body)})
}

func paymentSettings(a *App, r *http.Request) string {
	fields := pricingFields(a)
	if fields == "" {
		return `<p>Only original apps can be sold.</p>`
	}
	body := `<form method="POST" class="form record-editor">` + app.CSRFField(auth.CSRFToken(r)) + fields + `<div class="form-actions"><button type="submit">Save pricing</button><a href="/studio?view=payments">Back to Payments</a></div></form>`
	if originalApp(a) {
		items := "/apps/" + url.PathEscape(a.Slug) + "/items"
		body += `<section class="record-card"><h2>In-app pricing</h2>`
		if a.paid() || !a.Public {
			body += `<p>To sell individual items, choose <strong>Free to open</strong> here and <strong>Public</strong> in Settings. You can preview items privately.</p>`
		}
		body += `<p><a href="` + items + `?mode=request">Per request</a> · Charge credits for each new action, such as generating a report. Retrying the same request is free.</p>
<p><a href="` + items + `?mode=once">Per article or page</a> · Readers pay once in credits and can reopen the same item for free.</p>
<p class="text-muted">You keep all credits to spend on Micro. Credits cannot be withdrawn. Connect each item to a button in your app using the <a href="/developers#paid-items">SDK</a>.</p>
<a href="` + items + `">Manage paid items</a></section>`
	}
	return body
}

// ShareRequest changes only an owned app's discoverability, never its stored data.
type ShareRequest struct {
	Slug       string `json:"slug" required:"true" description:"The app to share"`
	Visibility string `json:"visibility" required:"true" description:"private, unlisted (anyone with the link), or public (listed in Apps)"`
}
type ShareResponse struct {
	URL        string `json:"url"`
	Collection string `json:"collection"`
	Visibility string `json:"visibility"`
	Review     string `json:"review,omitempty"`
}

func (Server) Share(ctx context.Context, req *ShareRequest, rsp *ShareResponse) error {
	owner := service.AccountFrom(ctx)
	if err := setVisibility(owner, req.Slug, req.Visibility); err != nil {
		return err
	}
	rsp.URL = "/apps/" + url.PathEscape(shareSlug(req.Slug))
	rsp.Collection = "/apps?author=" + url.QueryEscape(owner)
	rsp.Visibility = req.Visibility
	if a := GetApp(req.Slug); a != nil && a.Public {
		rsp.Review = a.visibilityLabel()
	}
	return nil
}
func setVisibility(owner, slug, visibility string) error {
	return publish(owner, slug, visibility, -1, -1)
}
func publish(owner, slug, visibility string, cents, credits int) error {
	return publishVersion(owner, slug, visibility, cents, credits, "")
}
func publishVersion(owner, slug, visibility string, cents, credits int, version string) error {
	if owner == "" {
		return fmt.Errorf("authentication required")
	}
	if cents < 0 && visibility != "private" && visibility != "unlisted" && visibility != "public" {
		return fmt.Errorf("choose private, unlisted or public")
	}
	mutex.Lock()
	a := apps[slug]
	if a == nil || a.AuthorID != owner {
		mutex.Unlock()
		return fmt.Errorf("app not found")
	}
	if version != "" && (version != releaseToken(a) || (!releaseAllowed(a) && !(visibility == "private" && a.visibilityLabel() == "Pending review"))) {
		mutex.Unlock()
		return fmt.Errorf("release changed or requires moderation")
	}
	// Resolve visibility under the lock so a pricing save cannot undo a sharing change.
	if cents >= 0 {
		visibility = "private"
		if a.Unlisted {
			visibility = "unlisted"
		}
		if a.Public {
			visibility = "public"
		}
	}
	wasPublic := a.Public
	if visibility != "private" {
		if err := checkAppSafety(a.Name, a.Description, a.Tags, a.HTML, a.Icon); err != nil {
			mutex.Unlock()
			return err
		}
	}
	old := *a
	if (cents > 0 || credits > 0) && (a.ID == "" || a.Official || a.Installation != nil || a.ForkedFrom != "") {
		mutex.Unlock()
		return fmt.Errorf("choose an original app to sell")
	}
	if cents >= 0 {
		a.Cents = cents
		a.Price = credits
	}
	if visibility == "unlisted" && a.paid() {
		*a = old
		mutex.Unlock()
		return fmt.Errorf("unlisted sharing requires a free app")
	}
	a.Public, a.Unlisted = visibility == "public", visibility == "unlisted"
	assignPublicSlug(a)
	a.UpdatedAt = time.Now()
	if err := saveLocked(); err != nil {
		*a = old
		mutex.Unlock()
		return err
	}
	if version != "" && visibility == "public" {
		// Persist the app before clearance. Failure leaves the submission pending.
		err := flag.MarkReviewed("app", slug, appPublicationRevision(a))
		mutex.Unlock()
		return err
	}
	moderation := *a
	mutex.Unlock()
	if wasPublic || moderation.Public {
		publishModerationReference(moderation)
	}
	return nil
}
