package studio

import (
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strings"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/origin"
	"mu/service/apps"
	"mu/service/chat"
)

const feedbackURL = "/studio?view=feedback"

func feedback(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	_, viewer := auth.TrySession(r)
	owner := ""
	if viewer != nil {
		owner = viewer.ID
	}
	if r.Method == http.MethodPost {
		r.Body = http.MaxBytesReader(w, r.Body, 8192)
		// A native form POST under no-referrer can have a null Origin.
		same := origin.SameOrigin(r) || (r.Header.Get("Origin") == "null" && r.Header.Get("Sec-Fetch-Site") == "same-origin")
		if owner == "" || r.ParseForm() != nil || !same || !auth.StrictCSRF(r) {
			app.Forbidden(w, r, "Sign in and reload Studio to continue.")
			return
		}
		if err := apps.ChangeFeedback(owner, r.PostFormValue("slug"), r.PostFormValue("close"), r.PostFormValue("question")); err != nil {
			app.Error(w, r, http.StatusBadRequest, err.Error())
			return
		}
		http.Redirect(w, r, feedbackURL, http.StatusSeeOther)
		return
	}
	if r.Method != http.MethodGet {
		app.MethodNotAllowed(w, r)
		return
	}
	q := r.URL.Query()
	projects := apps.FeedbackProjects(owner)
	project := q.Get("project")
	if project != "" {
		for _, p := range projects {
			if p.Request.ID == project {
				body := feedbackCard(p, false, "") + discussion(r, p, owner)
				app.Respond(w, r, app.Response{Title: "App feedback", HTML: body})
				return
			}
		}
		app.NotFound(w, r, "This feedback request is no longer open.")
		return
	}
	var b, options, cards strings.Builder
	esc := html.EscapeString
	csrf := ""
	if owner != "" {
		auth.SetCSRFCookie(w, r)
		csrf = app.CSRFField(auth.CSRFToken(r))
		b.WriteString(tabs("feedback"))
	}
	for _, p := range projects {
		if p.Request.ID != "" {
			if p.Mine && p.Slug == q.Get("app") {
				http.Redirect(w, r, feedbackURL+"&project="+url.QueryEscape(p.Request.ID), http.StatusSeeOther)
				return
			}
			cards.WriteString(feedbackCard(p, true, csrf))
		} else if p.Mine {
			selected := ""
			if p.Slug == q.Get("app") {
				selected = " selected"
			}
			options.WriteString(`<option value="` + esc(p.Slug) + `"` + selected + `>` + esc(p.Name) + `</option>`)
		}
	}
	b.WriteString(`<div class="page-stack"><section class="record-card"><h2>Creator feedback</h2><p>Try an app and tell its creator what worked or where you got stuck.</p><div class="form-actions"><a href="/chat?id=chat_Studio">Creator chat</a><a href="/studio?view=apps">My apps</a></div>`)
	if owner == "" {
		b.WriteString(`<p><a href="/login?redirect=%2Fstudio%3Fview%3Dfeedback">Sign in</a> to ask for feedback or join a discussion.</p>`)
	} else if options.Len() > 0 {
		open := ""
		if q.Has("app") {
			open = " open"
		}
		b.WriteString(`<details` + open + `><summary>Ask for feedback</summary><form method="post" action="` + feedbackURL + `" class="form page-stack">` + csrf + `<label>Free public app<select name="slug" required>` + options.String() + `</select></label><label>What should people test?<textarea name="question" rows="3" required maxlength="280" placeholder="Can you finish the first round on your phone? Where did you get stuck?"></textarea></label><p class="text-muted">Your question and discussion are public. Removing the request leaves the chat history public.</p><button type="submit">Share for feedback</button></form></details>`)
	} else {
		b.WriteString(`<p>To ask for feedback, publish a free app in <a href="/studio?view=apps">My apps</a>. Each app can have one open request.</p>`)
	}
	b.WriteString(`</section>`)
	if cards.Len() == 0 {
		b.WriteString(`<section class="record-card"><h3>No open requests yet</h3><p>Share a project with a question or introduce yourself in <a href="/chat?id=chat_Studio">creator chat</a>.</p></section>`)
	}
	b.WriteString(cards.String() + `</div>`)
	body := b.String()
	if owner == "" {
		body = app.PublicHub("Studio", body)
	}
	app.Respond(w, r, app.Response{Title: "Studio feedback", BodyClass: "studio-page", HTML: body})
}

func feedbackCard(p apps.FeedbackProject, board bool, csrf string) string {
	esc := html.EscapeString
	link := "/apps/" + esc(url.PathEscape(p.Link))
	topic := feedbackURL + "&amp;project=" + esc(url.QueryEscape(p.Request.ID))
	if !board {
		return `<section class="record-card" style="max-height:30dvh;overflow:auto;flex-shrink:0;overflow-wrap:anywhere"><div class="form-actions"><a href="` + feedbackURL + `">All requests</a><a href="` + link + `" target="_blank" rel="noopener">Try ` + esc(p.Name) + `</a></div><p>` + esc(p.Request.Question) + `</p></section>`
	}
	closeForm := ""
	if p.Mine {
		closeForm = `<form method="post" action="` + feedbackURL + `">` + csrf + `<input type="hidden" name="slug" value="` + esc(p.Slug) + `"><button class="btn btn-quiet" name="close" value="` + esc(p.Request.ID) + `">Remove request</button></form>`
	}
	return `<article class="record-card" style="overflow-wrap:anywhere"><h3><a href="` + topic + `">` + esc(p.Name) + `</a></h3><div class="text-muted">` + esc(p.Creator) + ` · ` + app.TimeAgo(p.Request.Posted) + `</div><p>` + esc(p.Request.Question) + `</p><div class="form-actions"><a class="btn" href="` + link + `" target="_blank" rel="noopener">Try app</a><a href="` + topic + `">Discuss</a>` + closeForm + `</div></article>`
}

// Public topics use the same persisted room and websocket as /chat. Only
// server-issued request IDs can select a room from this page.
func discussion(r *http.Request, p apps.FeedbackProject, owner string) string {
	room := "chat_studio-" + p.Request.ID
	if owner == "" {
		var rsp chat.MessagesResponse
		var b strings.Builder
		b.WriteString(`<section class="record-card"><h2>Public discussion</h2>`)
		if err := (chat.Server{}).Messages(r.Context(), &chat.MessagesRequest{Room: room}, &rsp); err != nil {
			b.WriteString(`<p>Discussion unavailable.</p>`)
		} else {
			for _, m := range rsp.Messages {
				b.WriteString(`<p style="overflow-wrap:anywhere"><strong>` + html.EscapeString(m.Author) + `</strong> ` + html.EscapeString(m.Content) + `</p>`)
			}
		}
		return b.String() + `<a href="/login?redirect=` + url.QueryEscape(feedbackURL+"&project="+p.Request.ID) + `">Sign in to reply</a></section>`
	}
	meta, _ := json.Marshal(map[string]any{"id": room, "title": p.Name, "authenticated": true, "username": owner})
	return fmt.Sprintf(chat.Template, "", "Public discussion") + `<script type="application/json" id="room-data">` + string(meta) + `</script>`
}
