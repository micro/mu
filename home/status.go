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

// Home defaults to the member's chosen house, or their sole eligible group.
func homeHouse(acc *auth.Account) (group.Group, bool) {
	groups, _, _ := group.List(acc.ID)
	var house group.Group
	count := 0
	for _, g := range groups {
		if g.Encrypted {
			continue
		}
		if g.ID == acc.HomeGroup {
			return g, false
		}
		house = g
		count++
	}
	if count == 1 {
		return house, false
	}
	return group.Group{}, count > 1
}

func statusURL(space string) string {
	if space == "" {
		return "/home"
	}
	return "/home?space=" + url.QueryEscape(space)
}

func changeStatus(w http.ResponseWriter, r *http.Request, acc *auth.Account) {
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	if r.ParseForm() != nil || !auth.StrictCSRF(r) {
		app.Error(w, r, http.StatusForbidden, "Reload Home and try again.")
		return
	}
	owner := acc.ID
	space := r.PostForm.Get("space")
	if space == "" {
		if house, needsChoice := homeHouse(acc); house.ID != "" || needsChoice {
			app.Error(w, r, http.StatusConflict, "Your Home changed. Reopen Home and try again.")
			return
		}
	}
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
	dest := statusURL(space)
	if house, _ := homeHouse(acc); house.ID == space {
		dest = "/home"
	}
	http.Redirect(w, r, dest+"#home-notes", http.StatusSeeOther)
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

func statusCard(r *http.Request, acc *auth.Account) string {
	owner := acc.ID
	house, needsChoice := homeHouse(acc)
	visit := r.URL.Query().Get("space")
	visiting := visit != "" && visit != house.ID
	if visiting {
		var err error
		house, err = group.Read(visit, owner)
		if err != nil || house.Encrypted {
			return `<section id="home-notes" class="home-status"><a href="/home">Return to your Home</a></section>`
		}
	} else if needsChoice {
		return `<section id="home-notes" class="home-status"><a href="/groups">Choose your Home group</a></section>`
	}

	space := house.ID
	audience := "Only you can see this"
	if space != "" {
		audience = "Visible to " + house.Name
	}
	var note homeStatus
	if err := withStatus(owner, space, func(current *homeStatus) (bool, error) {
		note = *current
		return false, nil
	}); err != nil {
		return `<section id="home-notes" class="home-status"><p>Status is unavailable.</p></section>`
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
	label := "Status"
	if space != "" {
		label = house.Name
	}
	b.WriteString(`<span class="home-status-label" title="` + html.EscapeString(audience) + `">` + html.EscapeString(label) + `</span>`)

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
<button type="submit">Save</button>`)
	if space != "" {
		b.WriteString(`<a class="home-status-chat" href="/chat?id=` + url.QueryEscape(group.RoomPrefix+space) + `">Chat</a>`)
	}
	b.WriteString(`</form></section>`)
	return b.String()
}
