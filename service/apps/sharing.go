package apps

import (
	"fmt"
	"html"
	"mu/internal/app"
	"mu/internal/auth"
	"net/http"
	"net/url"
	"time"
)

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
		visibility := r.PostFormValue("visibility")
		if visibility != "private" && visibility != "unlisted" && visibility != "public" {
			app.RespondError(w, 400, "Choose a visibility")
			return
		}
		mutex.Lock()
		a = apps[slug]
		if a == nil || a.AuthorID != acc.ID {
			mutex.Unlock()
			http.NotFound(w, r)
			return
		}
		if visibility == "unlisted" && a.Price > 0 {
			mutex.Unlock()
			app.RespondError(w, 400, "Unlisted sharing requires a free app")
			return
		}
		a.Public = visibility == "public"
		a.Unlisted = visibility == "unlisted"
		a.UpdatedAt = time.Now()
		mutex.Unlock()
		save()
		http.Redirect(w, r, "/apps/"+url.PathEscape(slug)+"/share", http.StatusSeeOther)
		return
	}
	auth.SetCSRFCookie(w, r)
	visibility := "private"
	if a.Unlisted {
		visibility = "unlisted"
	}
	if a.Public {
		visibility = "public"
	}
	body := `<p>Share the app itself. Your account, conversations and credit balance are not shared. Online features may still require the visitor to sign in.</p><form method="POST" class="form record-editor">` + app.CSRFField(auth.CSRFToken(r)) + `<label class="field-label">Who can use this app?<select name="visibility">`
	for _, o := range [][2]string{{"private", "Private — only you"}, {"unlisted", "Unlisted — anyone with the link"}, {"public", "Public — also listed in Apps and your collection"}} {
		selected := ""
		if visibility == o[0] {
			selected = " selected"
		}
		body += fmt.Sprintf(`<option value="%s"%s>%s</option>`, o[0], selected, html.EscapeString(o[1]))
	}
	body += `</select></label><p class="text-muted">Unlisted links can be forwarded and are not password-protected. Changing back to Private stops new visits; it cannot remove copies already downloaded.</p><div class="form-actions"><button>Save visibility</button><a href="/apps">Back to apps</a></div></form>`
	if visibility != "private" {
		body += `<div class="form-actions"><a data-app-share-link href="/apps/` + html.EscapeString(slug) + `">Open shared app</a><button type="button" data-app-copy-link>Copy link</button><p data-app-share-status role="status"></p></div>`
	}
	body += `<p><a href="/apps?author=` + url.QueryEscape(acc.ID) + `">Your public app collection</a> — only published apps appear here.</p>`
	app.Respond(w, r, app.Response{Title: "Share " + a.Name, HTML: app.EditorPage("/apps/"+slug, "Back to app", `<div class="page-stack">`+body+`</div>`)})
}
