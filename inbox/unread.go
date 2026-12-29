package inbox

// Marking a conversation unread again.
//
// The half a mailbox is unusable without. Opening something is reading it,
// which is right and is also how a thing you meant to come back to disappears
// into the pile — so there has to be a way to put it back. Every mail client
// has this and everybody uses it.

import (
	"html"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/thread"
)

// deleteButton removes a conversation and everything said on it.
//
// A mailbox you cannot delete from is a list that only grows. The record is
// somebody's own memory and nothing expires it, which is right — but that is a
// durability guarantee, not a reason to withhold the button.
//
// A confirm, because it is not undoable and the thing it takes is a
// conversation rather than a row.
func deleteButton(r *http.Request, id string) string {
	return `<form class="form-action" method="post" action="/inbox/delete" ` +
		`onsubmit="return confirm('Delete this conversation? What was said in it is gone.')">` +
		`<input type="hidden" name="id" value="` + html.EscapeString(id) + `">` +
		`<input type="hidden" name="_csrf" value="` + html.EscapeString(auth.CSRFToken(r)) + `">` +
		`<input type="hidden" name="return" value="` + html.EscapeString(inboxURL(r, "")) + `">` +
		`<button class="btn btn-danger" type="submit">Delete</button></form>`
}

// DeleteHandler serves POST /inbox/delete.
func DeleteHandler(w http.ResponseWriter, r *http.Request) {
	_, acc, err := auth.RequireSession(r)
	if err != nil {
		app.RedirectToLogin(w, r)
		return
	}
	if r.Method != http.MethodPost {
		Handler(w, r)
		return
	}
	if !auth.StrictCSRF(r) {
		app.Forbidden(w, r, "that request did not carry a valid token")
		return
	}
	if id := strings.TrimSpace(r.FormValue("id")); id != "" {
		// Scoped to the reader by thread.Delete, so somebody else's id removes
		// nothing rather than removing theirs.
		thread.Delete(acc.ID, id)
	}
	http.Redirect(w, r, inboxListReturn(r), http.StatusSeeOther)
}

// unreadButton is the control on an open conversation.
//
// Any read conversation can be returned to the unread collection.
func unreadButton(r *http.Request, id string) string {
	return `<form class="form-action" method="post" action="/inbox/unread">` +
		`<input type="hidden" name="id" value="` + html.EscapeString(id) + `">` +
		`<input type="hidden" name="_csrf" value="` + html.EscapeString(auth.CSRFToken(r)) + `">` +
		`<input type="hidden" name="return" value="` + html.EscapeString(inboxURL(r, "")) + `">` +
		`<button class="btn" type="submit">Mark unread</button></form>`
}

// UnreadHandler serves POST /inbox/unread.
//
// A path of its own rather than another branch on /inbox, because /inbox's own
// POST is the instruction box and the two are not variations of one another —
// one runs the agent and costs credits, this one sets a timestamp.
func UnreadHandler(w http.ResponseWriter, r *http.Request) {
	_, acc, err := auth.RequireSession(r)
	if err != nil {
		app.RedirectToLogin(w, r)
		return
	}
	// A GET here is a mailbox called "unread" — unlikely, and free to allow:
	// box names come from agent names, and reserving a word would be a rule
	// somebody has to know. The exact route wins over /inbox/ for the POST,
	// which is all this needs.
	if r.Method != http.MethodPost {
		Handler(w, r)
		return
	}
	if !auth.StrictCSRF(r) {
		app.Forbidden(w, r, "that request did not carry a valid token")
		return
	}
	id := strings.TrimSpace(r.FormValue("id"))
	if id != "" {
		thread.MarkUnread(acc.ID, id)
	}
	// Back to the list rather than to the conversation: you have just said you
	// have not dealt with this, and returning you to it would mark it read
	// again on the next render.
	http.Redirect(w, r, inboxListReturn(r), http.StatusSeeOther)
}

// inboxListReturn accepts only Inbox collection paths and preserves the
// supported filter/page values, never arbitrary redirect destinations.
func inboxListReturn(r *http.Request) string {
	u, err := url.Parse(r.FormValue("return"))
	if err != nil || u.IsAbs() || u.Host != "" || u.Opaque != "" || strings.Contains(u.Path, "\\") ||
		(u.Path != "/inbox" && !strings.HasPrefix(u.Path, "/inbox/")) {
		return "/inbox"
	}
	return inboxURL(&http.Request{URL: u}, "")
}

// markRead uses the same local mailbox selection as the list. No service fetches.
func markRead(w http.ResponseWriter, r *http.Request, owner string) {
	if !auth.StrictCSRF(r) {
		app.Forbidden(w, r, "Invalid CSRF token")
		return
	}
	reviewed, err := time.Parse(time.RFC3339Nano, r.PostFormValue("reviewed"))
	if err != nil || reviewed.IsZero() {
		app.BadRequest(w, r, "Missing message timestamp")
		return
	}
	scope := r.PostFormValue("scope")
	if scope != "all" && scope != "selected" {
		app.BadRequest(w, r, "Choose conversations to mark read")
		return
	}
	selected := map[string]bool{}
	for _, id := range r.PostForm["id"] {
		selected[id] = true
	}
	var ids []string
	for _, t := range filterThreads(r, inboxThreads(owner, r.URL.Path)) {
		if thread.Unread(t) && (scope == "all" || selected[t.ID]) {
			ids = append(ids, t.ID)
		}
	}
	thread.MarkSeenThrough(owner, ids, reviewed)
	destination := r.URL.Path
	if f := messageFilter(r); f != "all" {
		destination += "?filter=" + f
	}
	http.Redirect(w, r, destination, http.StatusSeeOther)
}

func unreadThreads(rows []thread.Thread) []thread.Thread {
	out := rows[:0]
	for _, t := range rows {
		if thread.Unread(t) {
			out = append(out, t)
		}
	}
	return out
}

// UnreadRow is the metadata needed by Home and Micro, without message bodies.
type UnreadRow struct {
	ID, Subject, Client, Group string
	Updated                    time.Time
}

// UnreadRows follows /inbox?filter=unread, including local and shared chats.
func UnreadRows(owner string) []UnreadRow {
	var out []UnreadRow
	for _, t := range unreadThreads(inboxThreads(owner, "/inbox")) {
		out = append(out, UnreadRow{t.ID, t.Subject, t.Client, "", t.Updated})
	}
	shared := sharedChatRows(owner, true)
	for _, c := range shared {
		out = append(out, UnreadRow{c.ID, c.Title, "group", c.Group, c.Updated})
	}
	if len(shared) > 0 {
		sort.SliceStable(out, func(i, j int) bool { return out[i].Updated.After(out[j].Updated) })
	}
	return out
}
