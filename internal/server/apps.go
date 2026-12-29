package server

import (
	"html"
	"net/http"
	"net/url"
	"strings"

	"mu/internal/app"
	"mu/internal/service"
)

// appIntroduction only handles the front door of an app. Resource URLs,
// forms, JSON requests and protocols continue through their normal handlers.
// Public information services open their real pages, never an introduction.
func appIntroduction(w http.ResponseWriter, r *http.Request, protected bool) bool {
	if r.Method != http.MethodGet || r.URL.RawQuery != "" || app.WantsJSON(r) || app.SendsJSON(r) {
		return false
	}
	descriptions := map[string]string{
		"mail":   "Read and send email, keep conversations together, and ask Micro to help you understand or draft a reply.",
		"events": "Keep track of your schedule and set reminders. Ask Micro what is coming up or remind you about something that matters.",
		"notes":  "Capture a thought, keep a list or save something you want to remember. Your notes are there when you or Micro need them.",
		"files":  "Upload and keep files in one place, then find and use them again in your conversations with Micro.",
		"docs":   "Create, import and edit documents. Work on them directly or ask Micro to help with the writing.",
	}
	for _, s := range service.Nav() {
		if s.Page != r.URL.Path || s.Page == "" {
			continue
		}
		description, featured := descriptions[s.Name]
		if !featured && !protected {
			return false
		}
		if description == "" {
			description = s.Description
		}
		subject := strings.ToLower(s.NavLabel())
		switch s.Name {
		case "events":
			subject = "scheduling"
		case "files":
			subject = "file storage"
		case "docs":
			subject = "documents"
		case "sms":
			subject = "messaging"
		case "islam":
			subject = "access to Islamic knowledge"
		}
		var b strings.Builder
		b.WriteString(`<section class="service-introduction"><span class="app-launcher-icon"><img src="/` + html.EscapeString(s.NavIcon()) + `" width="32" height="32" alt=""></span><div><h1>` + html.EscapeString(s.NavLabel()) + `</h1><p>Simple ` + html.EscapeString(subject) + ` for everyday life.</p></div><p>` + html.EscapeString(description) + `</p><p>Log in or create an account to use it with Micro.</p><div class="form-actions"><a class="btn" href="/login?redirect=` + url.QueryEscape(s.Page) + `">Log in</a><a class="link-button" href="/signup?redirect=` + url.QueryEscape(s.Page) + `">Create an account</a></div>`)
		b.WriteString(`<p><a href="/services">Explore all services</a></p></section>`)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Add("Vary", "Accept")
		w.Write([]byte(app.ConsoleHTML(s.NavLabel(), b.String(), nil, r.URL.Path)))
		return true
	}
	return false
}
