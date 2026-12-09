package home

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/data"
	"mu/internal/group"
	"mu/internal/push"
)

type statusMessage struct {
	Author string
	Text   string
	At     time.Time
}

type homeStatus struct {
	ID string
	statusMessage
	Replies []statusMessage
}

var (
	statusMu         sync.Mutex
	errStatusChanged = errors.New("The Home note changed. Reopen Home and try again.")
	errStatusDenied  = errors.New("This action is unavailable for this note.")
)

func statusKey(scope string) string {
	return fmt.Sprintf("home-status/%x.json", sha256.Sum256([]byte(scope)))
}

func forgetPersonalStatus(owner string) {
	statusMu.Lock()
	defer statusMu.Unlock()
	if err := data.DeleteFile(statusKey("personal:" + owner)); err != nil && !os.IsNotExist(err) {
		app.Log("home", "could not delete personal Home note: %v", err)
	}
}

// Status is separate from personal assistant memory and holds one current note per space.
func withStatus(owner, space string, fn func(*homeStatus) (bool, error)) error {
	read := func() error {
		statusMu.Lock()
		defer statusMu.Unlock()
		scope := "personal:" + owner
		if space != "" {
			scope = group.Scope(space)
		}
		key := statusKey(scope)
		var current homeStatus
		raw, err := data.LoadFile(key)
		switch {
		case err == nil:
			if err := json.Unmarshal(raw, &current); err != nil {
				return err
			}
		case !os.IsNotExist(err):
			return err
		}
		write, err := fn(&current)
		if err != nil || !write {
			return err
		}
		return data.SaveJSON(key, current)
	}
	if space != "" {
		return group.WithUnencryptedMember(space, owner, read)
	}
	return read()
}

// Remember the chosen note space on this device, scoped to the signed-in account.
func selectedStatusSpace(w http.ResponseWriter, r *http.Request, owner string) string {
	const name = "mu_home_note_space"
	prefix := fmt.Sprintf("%x:", sha256.Sum256([]byte(owner)))
	query := r.URL.Query()
	space := query.Get("space")
	if !query.Has("space") {
		if cookie, err := r.Cookie(name); err == nil && strings.HasPrefix(cookie.Value, prefix) {
			space = strings.TrimPrefix(cookie.Value, prefix)
		}
	}
	if space != "" {
		if g, err := group.Read(space, owner); err != nil || g.Encrypted {
			if query.Has("space") {
				return space
			}
			space = ""
		}
	}
	if query.Has("space") {
		cookie := &http.Cookie{
			Name: name, Value: prefix + space, Path: "/home", MaxAge: 30 * 24 * 60 * 60,
			HttpOnly: true, SameSite: http.SameSiteLaxMode,
			Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https",
		}
		if space == "" {
			cookie.MaxAge = -1
		}
		http.SetCookie(w, cookie)
	}
	return space
}

func statusURL(space string) string {
	if space == "" {
		return "/home"
	}
	return "/home?space=" + url.QueryEscape(space)
}

func changeStatus(w http.ResponseWriter, r *http.Request, owner string) {
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	if r.ParseForm() != nil || !auth.StrictCSRF(r) {
		app.Error(w, r, http.StatusForbidden, "Reload Home and try again.")
		return
	}
	space := r.PostForm.Get("space")
	text := strings.TrimSpace(r.PostForm.Get("text"))
	if text == "" || utf8.RuneCountInString(text) > 280 {
		app.Error(w, r, http.StatusBadRequest, "Write a note of 1 to 280 characters.")
		return
	}
	action := r.PostForm.Get("status_action")
	id := r.PostForm.Get("note")
	msg := statusMessage{Author: owner, Text: text, At: time.Now().UTC()}
	changed := false
	err := withStatus(owner, space, func(current *homeStatus) (bool, error) {
		if id != current.ID {
			return false, errStatusChanged
		}
		switch action {
		case "post":
			*current = homeStatus{ID: rand.Text(), statusMessage: msg}
		case "edit":
			if id == "" || current.Author != owner {
				return false, errStatusDenied
			}
			if current.Text == text {
				return false, nil
			}
			current.Text = text
		case "reply":
			if id == "" || space == "" {
				return false, errStatusDenied
			}
			current.Replies = append(current.Replies, msg)
			if len(current.Replies) > 20 {
				current.Replies = current.Replies[len(current.Replies)-20:]
			}
		default:
			return false, errStatusDenied
		}
		changed = true
		return true, nil
	})
	switch {
	case errors.Is(err, errStatusChanged):
		app.Error(w, r, http.StatusConflict, err.Error())
	case errors.Is(err, errStatusDenied):
		app.Error(w, r, http.StatusForbidden, err.Error())
	case err != nil:
		code, message := http.StatusInternalServerError, "Could not save the Home note. Try again."
		var failure interface{ HTTPStatus() int }
		if errors.As(err, &failure) {
			code, message = failure.HTTPStatus(), err.Error()
		}
		app.Error(w, r, code, message)
	default:
		if changed && space != "" {
			notifyStatus(owner, space, action)
		}
		http.Redirect(w, r, statusURL(space)+"#home-notes", http.StatusSeeOther)
	}
}

// A push can appear on a lock screen, so it carries no note text or group name.
func notifyStatus(owner, space, action string) {
	g, err := group.Read(space, owner)
	if err != nil || g.Encrypted {
		return
	}
	title := "New Home note"
	switch action {
	case "edit":
		title = "Home note updated"
	case "reply":
		title = "New reply to a Home note"
	}
	for member := range g.Members {
		if member != owner && !g.Muted[member] {
			push.Send(member, push.Notification{Title: title, URL: statusURL(space) + "#home-notes", From: "home-note"})
		}
	}
}

func statusCard(r *http.Request, owner, space string) string {
	groups, _, _ := group.List(owner)
	var note homeStatus
	if err := withStatus(owner, space, func(current *homeStatus) (bool, error) {
		note = *current
		return false, nil
	}); err != nil {
		return `<section id="home-notes" class="home-status"><p>Home note unavailable. <a href="/home">Open personal Home</a></p></section>`
	}
	var b strings.Builder
	b.WriteString(`<section id="home-notes" class="home-status" aria-label="Home note">`)
	label := "Personal"
	var spaces strings.Builder
	for _, g := range groups {
		if g.Encrypted {
			continue
		}
		current := ""
		if space == g.ID {
			current = ` aria-current="page"`
			label = g.Name
		}
		spaces.WriteString(`<a href="` + html.EscapeString(statusURL(g.ID)) + `#home-notes"` + current + `>` + html.EscapeString(g.Name) + `</a>`)
	}
	if spaces.Len() > 0 {
		b.WriteString(`<details class="home-status-spaces"><summary aria-label="Choose Home note space. Current space: ` + html.EscapeString(label) + `" title="` + html.EscapeString(label) + `"><span>` + html.EscapeString(label) + `</span></summary><nav aria-label="Home note spaces"><a href="/home?space=#home-notes">Personal</a>` + spaces.String())
		if space != "" {
			b.WriteString(`<a href="/chat?id=` + url.QueryEscape(group.RoomPrefix+space) + `">Group chat</a>`)
		}
		b.WriteString(`</nav></details>`)
	}
	if note.ID != "" {
		b.WriteString(`<p class="home-status-preview" title="` + html.EscapeString(note.Text) + `">` + html.EscapeString(note.Text) + `</p>`)
	} else {
		b.WriteString(`<p class="home-status-preview text-muted">No Home note</p>`)
	}
	b.WriteString(`<div class="home-status-actions">`)
	csrf := auth.CSRFToken(r)
	if space != "" && note.ID != "" {
		var replies strings.Builder
		replies.WriteString(statusText(note.statusMessage))
		for _, reply := range note.Replies {
			replies.WriteString(statusText(reply))
		}
		label := "Reply"
		if len(note.Replies) > 0 {
			label = fmt.Sprintf("Reply (%d)", len(note.Replies))
		}
		b.WriteString(statusForm(label, "reply", "Write a reply", "", space, csrf, note, replies.String(), ""))
	}
	edit := ""
	if note.ID != "" && note.Author == owner {
		edit = statusForm("Edit current note", "edit", "Edit Home note", note.Text, space, csrf, note, "", "")
	}
	b.WriteString(statusForm("Add note", "post", "Write a Home note", "", space, csrf, note, "", edit))
	b.WriteString(`</div></section>`)
	return b.String()
}

func statusText(msg statusMessage) string {
	return `<div class="home-status-message"><p>` + html.EscapeString(msg.Text) + `</p><small class="text-muted">` +
		html.EscapeString(msg.Author) + ` · <time datetime="` + msg.At.Format(time.RFC3339) + `" data-timestamp="` +
		fmt.Sprint(msg.At.Unix()) + `">` + html.EscapeString(app.TimeAgo(msg.At)) + `</time></small></div>`
}

func statusForm(label, action, prompt, value, space, csrf string, note homeStatus, before, after string) string {
	audience := "Only you can see this."
	if space != "" {
		audience = "Visible to members of this space."
	}
	if action == "post" && note.ID != "" {
		audience += " This replaces the current note and its replies."
	}
	return `<details><summary>` + label + `</summary>` + before + `<form method="post" action="/home" class="form"><p class="text-muted">` + audience + `</p>
<input type="hidden" name="_csrf" value="` + html.EscapeString(csrf) + `">
<input type="hidden" name="space" value="` + html.EscapeString(space) + `">
<input type="hidden" name="note" value="` + html.EscapeString(note.ID) + `">
<input type="hidden" name="status_action" value="` + action + `">
<textarea name="text" rows="2" maxlength="280" required aria-label="` + prompt + `" placeholder="` + prompt + `">` + html.EscapeString(value) + `</textarea>
<button type="submit">Save</button></form>` + after + `</details>`
}
