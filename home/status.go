package home

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/data"
	"mu/internal/group"
	"mu/internal/push"
	"mu/internal/user"
)

type statusMessage struct {
	Author string
	Text   string
	At     time.Time
}

type homeStatus struct {
	statusMessage
	Replies []statusMessage
	Updates map[string]statusMessage
}

var statusMu sync.Mutex

const publicStatusSpace = "public"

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

// Status is separate from personal assistant memory and holds one current line per author in a space.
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
	if space != "" && space != publicStatusSpace {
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
	if r.PostForm.Get("status_action") != "update" {
		http.Redirect(w, r, statusURL(space)+"#home-notes", http.StatusSeeOther)
		return
	}
	text := strings.Join(strings.Fields(r.PostForm.Get("text")), " ")
	if !utf8.ValidString(text) || utf8.RuneCountInString(text) > 160 {
		app.Error(w, r, http.StatusBadRequest, "Keep your status to 160 characters.")
		return
	}
	if space != "" {
		if err := auth.CheckPostRate(owner); err != nil {
			app.Error(w, r, http.StatusTooManyRequests, err.Error())
			return
		}
	}
	if space == publicStatusSpace {
		if !auth.CanPost(owner) {
			app.Error(w, r, http.StatusForbidden, "You cannot update your public status.")
			return
		}
		if err := user.SetStatus(owner, text); err != nil {
			app.Error(w, r, http.StatusBadRequest, err.Error())
			return
		}
		http.Redirect(w, r, statusURL(space)+"#home-notes", http.StatusSeeOther)
		return
	}

	changed := false
	err := withStatus(owner, space, func(current *homeStatus) (bool, error) {
		updates := statusUpdates(*current)
		if updates[owner].Text == text {
			return false, nil
		}
		if text == "" {
			delete(updates, owner)
		} else {
			updates[owner] = statusMessage{Author: owner, Text: text, At: time.Now().UTC()}
		}
		current.Updates = updates
		changed = true
		return true, nil
	})
	if err != nil {
		code, message := http.StatusInternalServerError, "Could not save your status. Try again."
		var failure interface{ HTTPStatus() int }
		if errors.As(err, &failure) {
			code, message = failure.HTTPStatus(), err.Error()
		}
		app.Error(w, r, code, message)
		return
	}
	if changed && space != "" {
		notifyStatus(owner, space)
	}
	http.Redirect(w, r, statusURL(space)+"#home-notes", http.StatusSeeOther)
}

// Convert the current note and replies from the old card into a line per author.
func statusUpdates(note homeStatus) map[string]statusMessage {
	if note.Updates != nil {
		return note.Updates
	}
	updates := make(map[string]statusMessage)
	if note.Author != "" {
		updates[note.Author] = note.statusMessage
	}
	for _, reply := range note.Replies {
		updates[reply.Author] = reply
	}
	return updates
}

// A push can appear on a lock screen, so it carries no note text or group name.
func notifyStatus(owner, space string) {
	g, err := group.Read(space, owner)
	if err != nil || g.Encrypted {
		return
	}
	for member := range g.Members {
		if member != owner && !g.Muted[member] {
			push.Send(member, push.Notification{Title: "Home status updated", URL: statusURL(space) + "#home-notes", From: "home-note"})
		}
	}
}

func statusCard(r *http.Request, owner, space string) string {
	groups, _, _ := group.List(owner)
	label, audience := "Personal", "Only you can see this"
	var note homeStatus
	if space == publicStatusSpace {
		label, audience = "Public", "Visible on your public profile"
		note.statusMessage = statusMessage{Author: owner, Text: user.Status(owner)}
	} else if err := withStatus(owner, space, func(current *homeStatus) (bool, error) {
		note = *current
		return false, nil
	}); err != nil {
		return `<section id="home-notes" class="home-status"><a href="/home?space=">Return to personal status</a></section>`
	}

	var spaces strings.Builder
	for _, g := range groups {
		if g.Encrypted {
			continue
		}
		current := ""
		if space == g.ID {
			current = ` aria-current="page"`
			label, audience = g.Name, "Visible to "+g.Name
		}
		spaces.WriteString(`<a href="` + html.EscapeString(statusURL(g.ID)) + `#home-notes"` + current + `>` + html.EscapeString(g.Name) + `</a>`)
		if space == g.ID {
			spaces.WriteString(`<a href="/chat?id=` + url.QueryEscape(group.RoomPrefix+g.ID) + `">Group chat</a>`)
		}
	}
	updates := statusUpdates(note)
	rows := make([]statusMessage, 0, len(updates))
	for _, msg := range updates {
		if msg.Text != "" {
			rows = append(rows, msg)
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].At.Equal(rows[j].At) {
			return rows[i].Author < rows[j].Author
		}
		return rows[i].At.After(rows[j].At)
	})

	var b strings.Builder
	b.WriteString(`<section id="home-notes" class="home-status" aria-label="Home status"><div class="home-status-main">`)
	b.WriteString(`<details class="home-status-spaces"><summary aria-label="Choose status audience. Current: ` + html.EscapeString(label) + `"><span>` + html.EscapeString(label) +
		`</span></summary><nav aria-label="Status audience"><a href="/home?space=#home-notes">Personal</a><a href="/home?space=public#home-notes">Public profile</a>` + spaces.String() + `</nav></details>`)
	if len(rows) > 0 {
		b.WriteString(`<ul class="home-status-list" aria-label="Status updates">`)
		for _, msg := range rows {
			author := msg.Author
			if author == owner {
				author = "You"
			}
			b.WriteString(`<li><strong>` + html.EscapeString(author) + `</strong><span title="` + html.EscapeString(msg.Text) + `">` + html.EscapeString(msg.Text) + `</span></li>`)
		}
		b.WriteString(`</ul>`)
	}
	b.WriteString(`</div><form action="/home" method="post" class="home-status-input" aria-label="` + html.EscapeString(audience) + `">
<input type="hidden" name="_csrf" value="` + html.EscapeString(auth.CSRFToken(r)) + `">
<input type="hidden" name="space" value="` + html.EscapeString(space) + `">
<input type="hidden" name="status_action" value="update">
<input name="text" maxlength="160" autocomplete="off" aria-label="Your status. ` + html.EscapeString(audience) + `" placeholder="Set your status" value="` + html.EscapeString(updates[owner].Text) + `">
<button type="submit">Save</button></form></section>`)
	return b.String()
}
