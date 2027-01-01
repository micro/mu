package studio

import (
	"errors"
	"html"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/userdb"
	"mu/service/apps"
)

const requestsURL = "/studio?view=requests"
const requestsNS = apps.StudioRequestsNamespace

func requestURL(id string) string { return requestsURL + "&request=" + url.QueryEscape(id) }
func requestText(r userdb.Record, key string) string {
	s, _ := r.Data[key].(string)
	return s
}
func requestClosed(r userdb.Record) bool { v, _ := r.Data["closed"].(bool); return v }

func ForgetRequests(owner string) error {
	if _, err := userdb.DeleteOwner(projectsNS, owner); err != nil {
		return err
	}
	if err := apps.PrepareStudioRequests(); err != nil {
		return err
	}
	_, err := userdb.DeleteOwner(requestsNS, owner)
	return err
}

func requestsHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		app.MethodNotAllowed(w, r)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	_, acc := auth.TrySession(r)
	owner := ""
	if acc != nil {
		owner = acc.ID
	}
	if r.Method == http.MethodPost {
		if owner == "" {
			app.RedirectToLogin(w, r)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 8*1024)
		if err := r.ParseForm(); err != nil {
			app.Error(w, r, 400, "Invalid request")
			return
		}
		if !auth.StrictCSRF(r) {
			app.Forbidden(w, r, "Invalid CSRF token")
			return
		}
	}
	if err := apps.PrepareStudioRequests(); err != nil {
		app.Log("studio", "Requests relocation: %v", err)
		app.Error(w, r, http.StatusServiceUnavailable, "Requests are temporarily unavailable.")
		return
	}
	if r.Method == http.MethodPost {
		postRequest(w, r, owner)
		return
	}
	auth.SetCSRFCookie(w, r)
	var b strings.Builder
	b.WriteString(`<div class="page-stack"><section class="record-card"><h2>App requests</h2><p>Post an idea for an app you would like someone to build. Your request appears on this public board, where other people on this server can reply or offer to build it. Your account name is visible. Posting does not start a build or take a payment.</p>`)
	if owner == "" {
		b.WriteString(`<div class="form-actions"><a class="btn" href="/login?redirect=` + url.QueryEscape(requestsURL) + `">Sign in to request an app</a></div>`)
	} else if r.URL.Query().Get("request") == "" {
		b.WriteString(requestForm(r, "create", "", `<label class="field-label">App name<input name="title" maxlength="100" required></label><label class="field-label">What should it do?<textarea name="body" rows="4" maxlength="800" required></textarea></label><button type="submit">Request an app</button>`))
	}
	b.WriteString(`</section>`)
	if id := r.URL.Query().Get("request"); id != "" {
		rec, err := publicRequest(owner, id)
		if err != nil {
			requestError(w, r, err)
			return
		}
		b.WriteString(`<p><a href="/studio?view=requests">All requests</a></p>` + requestCard(*rec, true))
		if owner == rec.Owner {
			label, action := "Close request", "close"
			if requestClosed(*rec) {
				label, action = "Reopen request", "reopen"
			}
			b.WriteString(`<div class="form-actions">` + requestForm(r, action, id, `<button type="submit">`+label+`</button>`) + requestForm(r, "delete", id, `<button type="submit">Delete request</button>`) + `</div>`)
		}
		const replyLimit = 30
		replyOffset, _ := strconv.Atoi(r.URL.Query().Get("replies"))
		replyOffset = max(0, replyOffset)
		replies, more, err := userdb.PageVisible(requestsNS, owner, "replies", "public", map[string]interface{}{"post": id}, replyOffset, replyLimit, apps.StudioRequestVisibility(owner))
		if err != nil {
			requestError(w, r, err)
			return
		}
		b.WriteString(`<section class="record-card"><h2>Replies</h2>`)
		if len(replies) == 0 {
			b.WriteString(`<p>No replies yet.</p>`)
		}
		for _, reply := range replies {
			b.WriteString(`<article class="list-row"><div class="grow"><strong>` + html.EscapeString(reply.Owner) + `</strong><p>` + html.EscapeString(requestText(reply, "text")) + `</p><span class="text-muted">` + html.EscapeString(app.TimeAgo(reply.Created)) + `</span></div>`)
			if reply.Owner == owner {
				b.WriteString(requestForm(r, "delete-reply", id, `<input type="hidden" name="reply" value="`+html.EscapeString(reply.ID)+`"><button type="submit">Delete</button>`))
			}
			b.WriteString(`</article>`)
		}
		if replyOffset > 0 || more {
			b.WriteString(`<div class="form-actions">`)
			link := html.EscapeString(requestURL(id))
			if replyOffset > 0 {
				b.WriteString(`<a href="` + link + `&amp;replies=` + strconv.Itoa(max(0, replyOffset-replyLimit)) + `">Newer replies</a>`)
			}
			if more {
				b.WriteString(`<a href="` + link + `&amp;replies=` + strconv.Itoa(replyOffset+replyLimit) + `">Older replies</a>`)
			}
			b.WriteString(`</div>`)
		}
		if owner != "" {
			b.WriteString(requestForm(r, "reply", id, `<label class="field-label">Offer to build or ask a question<textarea name="body" rows="3" maxlength="600" required></textarea></label><button type="submit">Reply</button>`))
		}
		b.WriteString(`</section>`)
	} else {
		offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
		if offset < 0 {
			offset = 0
		}
		const limit = 30
		records, more, err := userdb.PageVisible(requestsNS, owner, "posts", "public", nil, offset, limit, apps.StudioRequestVisibility(owner))
		if err != nil {
			requestError(w, r, err)
			return
		}
		if len(records) == 0 {
			b.WriteString(`<p>No requests yet. Describe a problem worth solving.</p>`)
		}
		for _, rec := range records {
			b.WriteString(requestCard(rec, false))
		}
		b.WriteString(`<div class="form-actions">`)
		if offset > 0 {
			b.WriteString(`<a href="` + requestsURL + `&amp;offset=` + strconv.Itoa(max(0, offset-limit)) + `">Previous</a>`)
		}
		if more {
			b.WriteString(`<a href="` + requestsURL + `&amp;offset=` + strconv.Itoa(offset+limit) + `">Next</a>`)
		}
		b.WriteString(`</div>`)
	}
	b.WriteString(`</div>`)
	body := app.PageControls("", tabs("requests"), "") + b.String()
	if owner == "" {
		body = app.PublicHub("Studio", b.String())
	}
	app.Respond(w, r, app.Response{Title: "Studio", BodyClass: "studio-page", HTML: body})
}

func requestForm(r *http.Request, action, id, fields string) string {
	return `<form method="post" action="/studio?view=requests" class="form">` + app.CSRFField(auth.CSRFToken(r)) + `<input type="hidden" name="action" value="` + html.EscapeString(action) + `"><input type="hidden" name="request" value="` + html.EscapeString(id) + `">` + fields + `</form>`
}

func requestCard(rec userdb.Record, detail bool) string {
	title := html.EscapeString(requestText(rec, "title"))
	state := "Open"
	if requestClosed(rec) {
		state = "Closed"
	}
	heading := title
	if !detail {
		heading = `<a href="` + html.EscapeString(requestURL(rec.ID)) + `">` + title + `</a>`
	}
	return `<article class="record-card"><div class="section-card-head"><h2>` + heading + `</h2><span class="text-muted">` + state + `</span></div><p>` + html.EscapeString(requestText(rec, "body")) + `</p><p class="text-muted">` + html.EscapeString(rec.Owner) + ` · ` + html.EscapeString(app.TimeAgo(rec.Created)) + `</p></article>`
}

func publicRequest(owner, id string) (*userdb.Record, error) {
	rec, err := userdb.Get(requestsNS, owner, "posts", id)
	if err != nil {
		return nil, err
	}
	if !rec.Public || !apps.StudioRequestVisibility(owner)(*rec) {
		return nil, userdb.ErrNotFound
	}
	return rec, nil
}
func validText(value string, maxChars int) bool {
	return strings.TrimSpace(value) != "" && utf8.RuneCountInString(value) <= maxChars
}

func postRequest(w http.ResponseWriter, r *http.Request, owner string) {
	action, id := r.PostFormValue("action"), r.PostFormValue("request")
	var err error
	if action == "create" || action == "reply" {
		if !auth.CanPost(owner) {
			app.Forbidden(w, r, auth.PostBlockReason(owner))
			return
		}
		if err = auth.CheckPostRate(owner); err != nil {
			app.Error(w, r, 429, err.Error())
			return
		}
	}
	switch action {
	case "create":
		title, body := strings.TrimSpace(r.PostFormValue("title")), strings.TrimSpace(r.PostFormValue("body"))
		if !validText(title, 100) || !validText(body, 800) {
			app.Error(w, r, 400, "Enter an app name and description within the character limits.")
			return
		}
		var rec *userdb.Record
		rec, err = userdb.Create(requestsNS, owner, "posts", map[string]interface{}{"title": title, "body": body, "slug": "", "closed": false}, true)
		if err == nil {
			id = rec.ID
		}
	case "reply", "close", "reopen", "delete", "delete-reply":
		var rec *userdb.Record
		rec, err = publicRequest(owner, id)
		if err != nil {
			break
		}
		switch action {
		case "reply":
			body := strings.TrimSpace(r.PostFormValue("body"))
			if !validText(body, 600) {
				app.Error(w, r, 400, "Write a reply within the character limit.")
				return
			}
			_, err = userdb.Create(requestsNS, owner, "replies", map[string]interface{}{"post": id, "text": body}, true)
		case "close", "reopen":
			if rec.Owner != owner {
				err = userdb.ErrForbidden
				break
			}
			rec.Data["closed"] = action == "close"
			_, err = userdb.Update(requestsNS, owner, "posts", id, rec.Data, true)
		case "delete":
			err = userdb.Delete(requestsNS, owner, "posts", id)
			if err == nil {
				id = ""
			}
		case "delete-reply":
			reply, e := userdb.Get(requestsNS, owner, "replies", r.PostFormValue("reply"))
			if e != nil {
				err = e
				break
			}
			if !reply.Public || requestText(*reply, "post") != id {
				err = userdb.ErrNotFound
				break
			}
			err = userdb.Delete(requestsNS, owner, "replies", reply.ID)
		}
	default:
		app.Error(w, r, 400, "Unknown request action")
		return
	}
	if err != nil {
		requestError(w, r, err)
		return
	}
	target := requestsURL
	if id != "" {
		target = requestURL(id)
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}
func requestError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, userdb.ErrNotFound):
		app.Error(w, r, 404, "Request not found.")
	case errors.Is(err, userdb.ErrForbidden):
		app.Forbidden(w, r, "You do not own this entry.")
	case errors.Is(err, userdb.ErrFull):
		app.Error(w, r, 409, "You have reached the record limit.")
	default:
		app.Log("studio", "Requests: %v", err)
		app.Error(w, r, 503, "Requests are temporarily unavailable.")
	}
}
