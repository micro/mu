package app

import (
	"html"
	"mu/internal/auth"
	"net/http"
)

// RespondPublic uses the landing shell for informational pages.
func RespondPublic(w http.ResponseWriter, r *http.Request, resp Response) {
	if WantsJSON(r) {
		Respond(w, r, resp)
		return
	}
	_, acc := auth.TrySession(r)
	heading := `<h1>` + html.EscapeString(resp.Title) + `</h1>`
	if r.URL.Path == "/status" {
		heading = PublicIntro("page-title", resp.Title, resp.Description)
	}
	page := ConsoleHTML(resp.Title, heading+resp.HTML, acc, r.URL.RequestURI())
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, private")
	w.Write([]byte(page)) //nolint:errcheck
}

// PublicIntro renders the single title and summary of a public view or reference page.
func PublicIntro(id, title, summary string) string {
	return `<div class="public-intro"><h1 id="` + html.EscapeString(id) + `">` + html.EscapeString(title) + `</h1><p>` + html.EscapeString(summary) + `</p></div>`
}
