package server

import (
	"net/http"
	"net/url"
	"strings"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/thread"
	"mu/service/events"
)

// Keep old settings URLs and posted forms working after moving their owner.
func eventsPageHandler(w http.ResponseWriter, r *http.Request) {
	view, action := r.URL.Query().Get("view"), r.FormValue("action")
	if view == "brief" || view == "research" || action == "brief-schedule" || action == "checkin-schedule" || action == "research-schedule" {
		destination := "/studio?view=workflows&mode=updates"
		if view == "research" || action == "research-schedule" {
			destination += "#research"
		}
		if action == "checkin-schedule" {
			destination += "#checkin"
		}
		http.Redirect(w, r, destination, http.StatusTemporaryRedirect)
		return
	}
	if sourceID := strings.TrimSpace(r.FormValue("source")); sourceID != "" {
		sess, _ := auth.TrySession(r)
		if sess == nil {
			events.Handler(w, r)
			return
		}
		if !((r.Method == http.MethodGet && r.URL.Query().Get("new") == "1") ||
			(r.Method == http.MethodPost && r.FormValue("action") == "create")) {
			app.BadRequest(w, r, "Invalid Inbox event handoff")
			return
		}
		conversation := thread.Get(sess.Account, sourceID)
		if conversation == nil {
			app.NotFound(w, r, "Source conversation not found")
			return
		}
		title := strings.TrimSpace(conversation.Subject)
		if title == "" {
			title = "Untitled"
		}
		if chars := []rune(title); len(chars) > 140 {
			title = string(chars[:140])
		}
		sourceURL := "/inbox?id=" + url.QueryEscape(conversation.ID)
		events.HandlerWithDraft(w, r, &events.Draft{
			Title:       title,
			SourceRef:   conversation.ID,
			SourceURL:   sourceURL,
			SourceLabel: "From Inbox",
			BackLabel:   "Conversation",
		})
		return
	}
	events.Handler(w, r)
}
