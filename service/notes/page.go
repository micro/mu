package notes

// The page for what you and your agents have written down.
//
// This service had no page at all. Its tile in the catalogue was dead and
// /cache was a 404, while the only place a person could read their own notes
// was a card on /account — the wrong home for the thing an agent writes to.
//
// The first version of this page was that card moved across: a row per note and
// a one-line form reading "Remember that my … is …". That is a memory widget,
// not notes. A note has a body you write into, you open one to read it, and you
// change it and save. So: a list you click into, an editor with a textarea, and
// a New note button — the same three things every notes app has ever had.

import (
	"html"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/notes"
)

// maxText is as long as one note may be.
//
// Notes are read back into the system prompt of every question the owner asks,
// so their total length is a real cost paid on every turn — fifty notes of
// unbounded size is a prompt nobody can afford. Long enough to write in, short
// enough that fifty of them still fit.
const maxText = 2000

// Handler serves /notes.
func Handler(w http.ResponseWriter, r *http.Request) {
	sess, _, err := auth.RequireSession(r)
	if err != nil {
		app.RedirectToLogin(w, r)
		return
	}
	who := sess.Account

	if r.Method == http.MethodPost {
		handlePost(w, r, who)
		return
	}

	entries := notes.All(who)

	if app.WantsJSON(r) {
		app.RespondJSON(w, map[string]any{"notes": entries})
		return
	}

	q := r.URL.Query()
	if id := q.Get("id"); id != "" {
		for _, e := range entries {
			if e.ID == id {
				q.Set("note", e.Title)
				break
			}
		}
	}
	if title := strings.TrimSpace(q.Get("note")); title != "" {
		if text := notes.Get(who, title); text != "" {
			source, noteID := "", ""
			for _, e := range entries {
				if strings.EqualFold(e.Title, title) {
					noteID = e.ID
					if e.SourceThread != "" {
						source = `<p class="text-sm text-muted">Remembered from <a href="/inbox?id=` + html.EscapeString(urlArg(e.SourceThread)) + `">a conversation</a> · ` + html.EscapeString(e.UpdatedAt.Format("2 Jan 2006")) + `</p>`
					}
					break
				}
			}
			if q.Get("edit") == "1" {
				render(w, r, "Edit note", app.EditorPage("/notes", "All notes", editor(r, title, text)))
				return
			}
			body := app.CollectionControls("", `<a href="/notes">All notes</a>`+app.ActionLink("/notes?id="+urlArg(noteID)+"&edit=1", "Edit"), "") + source + `<article class="reader-content">` + string(app.RenderLinesNoImages([]byte(text))) + `</article>`

			render(w, r, title, body)
			return
		}
		// A note that is not there any more — deleted in another tab, or a
		// guessed URL. The list is a better answer than an error.
		http.Redirect(w, r, "/notes", http.StatusSeeOther)
		return
	}
	if q.Get("new") != "" {
		render(w, r, "New note", app.EditorPage("/notes", "All notes", editor(r, "", "")))
		return
	}

	render(w, r, "Notes", list(entries))
}

// HomePreview shows the account's two most recently edited notes.
func HomePreview(owner string) string {
	entries := notes.All(owner)
	sort.SliceStable(entries, func(i, j int) bool {
		return entries[i].UpdatedAt.After(entries[j].UpdatedAt)
	})
	var body strings.Builder
	for _, entry := range entries[:min(2, len(entries))] {
		body.WriteString(app.CollectionItem("/notes?id="+urlArg(entry.ID), entry.Title, preview(entry.Text), ""))
	}
	if body.Len() == 0 {
		body.WriteString(`<p>Write a note or ask Micro to save one.</p>`)
	}
	body.WriteString(`<p><a href="/notes?new=1">Add note</a></p>`)
	return app.PreviewCard("home-notes", "Notes", "/notes", body.String())
}

// list is every note, newest change first, each one a link into the editor.
func list(entries []*notes.Entry) string {
	var b strings.Builder
	b.WriteString(app.CollectionControls("", app.ActionLink("/notes?new=1", "New"), ""))

	if len(entries) == 0 {
		// Most accounts land here, because an agent only writes a note when a
		// conversation happens to contain something durable. "Nothing yet" on
		// its own reads as broken, so say what makes one appear.
		b.WriteString(`<div class="card"><p class="text-sm text-muted">No notes yet. Say ` +
			`"remember that I'm in London" to an agent and it will show up here, or write one ` +
			`yourself.</p></div>`)
		return b.String()
	}

	// Newest change first: the note you touched last is the one you are most
	// likely to want again, and the store keeps them in the order they were
	// first written.
	ordered := make([]*notes.Entry, len(entries))
	copy(ordered, entries)
	for i, j := 0, len(ordered)-1; i < j; i, j = i+1, j-1 {
		ordered[i], ordered[j] = ordered[j], ordered[i]
	}

	b.WriteString(`<div class="collection-list">`)
	for _, e := range ordered {
		when := e.UpdatedAt
		if when.IsZero() {
			when = e.CreatedAt
		}
		b.WriteString(app.CollectionItem("/notes?id="+urlArg(e.ID), e.Title, preview(e.Text), app.TimeAgo(when)))
	}
	b.WriteString(`</div>`)
	return b.String()
}

// editor writes one note. An empty title means a new one.
func editor(r *http.Request, title, text string) string {
	csrf := html.EscapeString(auth.CSRFToken(r))

	titleField := `<input name="title" aria-label="Title" class="record-title" required maxlength="40" ` +
		`placeholder="Title" autofocus value="` + html.EscapeString(title) + `">`
	if title != "" {
		// The title is the note's address — rewriting it would leave the old
		// note behind and make a second one. Renaming means delete and write,
		// and it is not worth a control that looks like an edit and is not.
		titleField = `<input class="record-title" value="` + html.EscapeString(title) +
			`" readonly aria-label="Title">` +
			`<input type="hidden" name="title" value="` + html.EscapeString(title) + `">`
	}

	var b strings.Builder
	b.WriteString(`<div class="page-stack"><form method="POST" action="/notes" class="form record-editor document-editor">` +
		`<input type="hidden" name="_csrf" value="` + csrf + `">` +
		`<input type="hidden" name="save" value="1">` +
		titleField +
		`<textarea name="text" aria-label="Note" class="record-body" rows="14" required maxlength="` +
		strconv.Itoa(maxText) + `" placeholder="Write it down">` + html.EscapeString(text) + `</textarea>` +
		`<div class="record-actions"><button type="submit">Save</button></div></form>`)

	if title != "" {
		b.WriteString(`<form method="POST" action="/notes" class="form-action note-delete" ` +
			`onsubmit="return confirm('Delete this note?')">` +
			`<input type="hidden" name="_csrf" value="` + csrf + `">` +
			`<input type="hidden" name="delete" value="` + html.EscapeString(title) + `">` +
			`<button type="submit" class="link-button danger">Delete</button></form>`)
	}
	b.WriteString(`</div>`)
	return b.String()
}

// handlePost saves one note or deletes one.
func handlePost(w http.ResponseWriter, r *http.Request, who string) {
	if err := r.ParseForm(); err != nil {
		app.Error(w, r, http.StatusBadRequest, "could not read that form")
		return
	}
	if !auth.ValidCSRF(r) {
		app.Error(w, r, http.StatusForbidden, "expired form, try again")
		return
	}
	switch {
	case r.Form.Get("save") != "":
		title := strings.TrimSpace(r.Form.Get("title"))
		text := strings.TrimSpace(r.Form.Get("text"))
		if len(text) > maxText {
			text = text[:maxText]
		}
		source := ""
		for _, entry := range notes.All(who) {
			if strings.EqualFold(entry.Title, title) {
				source = entry.SourceThread
				break
			}
		}
		notes.AddFrom(who, title, text, source)
		destination := "/notes"
		for _, entry := range notes.All(who) {
			if strings.EqualFold(entry.Title, title) {
				destination += "?id=" + urlArg(entry.ID)
				break
			}
		}
		http.Redirect(w, r, destination, http.StatusSeeOther)
		return
	case r.Form.Get("delete") != "":
		notes.Delete(who, r.Form.Get("delete"))
	}
	http.Redirect(w, r, "/notes", http.StatusSeeOther)
}

// render wraps a body in the page shell.
func render(w http.ResponseWriter, r *http.Request, title, body string) {
	app.Respond(w, r, app.Response{Title: title, Description: "What you and your agents have written down", HTML: body})
}

// preview is the first line or so of a note, for the card that opens it.
func preview(text string) string {
	text = strings.TrimSpace(strings.ReplaceAll(text, "\n", " "))
	if len(text) <= 120 {
		return text
	}
	cut := text[:120]
	if i := strings.LastIndex(cut, " "); i > 60 {
		cut = cut[:i]
	}
	return cut + "…"
}

func urlArg(s string) string { return url.QueryEscape(s) }
