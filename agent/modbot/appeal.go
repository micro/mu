package modbot

import (
	"html"
	"net/http"
	"net/url"
	"strings"

	"mu/internal/app"
	"mu/internal/auth"
)

// AppealHandler gives the author one narrow path from a private Modbot notice
// to human review. It is deliberately not a catalogue, moderation dashboard or
// model interaction: the opaque review key resolves only after session
// ownership is verified, and POST merely moves the existing row to Admin.
func AppealHandler(w http.ResponseWriter, r *http.Request) {
	_, acc, err := auth.RequireSession(r)
	if err != nil {
		app.RedirectToLogin(w, r)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	key := strings.TrimSpace(r.URL.Query().Get("review"))
	review, ok := AppealReview(key, acc.ID)
	if !ok {
		app.NotFound(w, r, "Review not found")
		return
	}
	if r.Method == http.MethodPost {
		if err := r.ParseForm(); err != nil || !auth.StrictCSRF(r) {
			app.Forbidden(w, r, "Could not verify form")
			return
		}
		if err := Appeal(key, acc.ID); err != nil {
			app.BadRequest(w, r, "This publication changed or can no longer be appealed")
			return
		}
		http.Redirect(w, r, "/agent/modbot/appeal?review="+url.QueryEscape(key), http.StatusSeeOther)
		return
	}
	if r.Method != http.MethodGet {
		app.MethodNotAllowed(w, r)
		return
	}
	auth.SetCSRFCookie(w, r)
	reference := html.EscapeString(review.Kind + " · " + review.ID)
	body := `<div class="page-stack"><p class="text-muted">` + reference + `</p>`
	switch {
	case review.Appealed && review.Status == "manual":
		body += `<div class="card"><h2>Human review requested</h2><p>An operator will review the reversible visibility decision. Your publication remains hidden while the request is pending.</p></div>`
	case review.Status == "hidden" && review.Notice != noticeRestored:
		body += `<div class="card"><h2>Public visibility is paused</h2><p>This publication was hidden, not deleted. You can ask the instance operator to review that decision.</p></div><form method="POST" class="form record-editor">` + app.CSRFField(auth.CSRFToken(r)) + `<div class="form-actions"><button class="btn" type="submit">Request human review</button></div></form>`
	case review.Status == "cleared" || review.Notice == noticeRestored:
		body += `<div class="card"><h2>Publication restored</h2><p>The visibility decision was reviewed and the publication is public again.</p></div>`
	default:
		body += `<div class="card"><h2>Review in progress</h2><p>No action is needed while this decision is being processed.</p></div>`
	}
	body += `<div class="form-actions"><a href="` + html.EscapeString(chatLink(key)) + `">Ask Modbot about this</a><a href="/inbox">Back to Inbox</a></div></div>`
	app.Respond(w, r, app.Response{Title: "Publication review", Description: "Request human review of a public-content visibility decision", HTML: body})
}
