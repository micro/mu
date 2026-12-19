package contacts

// The address book, for the person who owns it.
//
// Contacts was headless: a real service with real per-user data that only an
// agent could reach. That is the wrong shape for this product — two doors onto
// one set of services, and a service that appears in one of them is half built.
// It was also the thing you would most want to check by eye, since an agent
// mailing the wrong Sarah is a mistake you find out about afterwards.
//
// The page does exactly what the tools do, through the same functions, so the
// two cannot drift.

import (
	"fmt"
	"html"
	"net/http"
	neturl "net/url"
	"strings"

	"mu/internal/app"
	"mu/internal/auth"
)

// Handler serves /contacts.
func Handler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost && r.URL.Path == "/contacts/import" {
		importHandler(w, r)
		return
	}
	if r.Method == http.MethodPost {
		// Searching posts too, because the name somebody looks up is one of the
		// people they know and does not belong in a URL. Told apart from add and
		// remove by which field arrived rather than by a second path — on whether
		// it arrived, not on its value, so pressing Search on an empty box is a
		// search that matched everyone and not an add with no name.
		_ = r.ParseForm()
		if _, searching := r.PostForm["q"]; !searching {
			action := strings.Trim(strings.TrimPrefix(r.URL.Path, "/contacts"), "/")
			handleAction(w, r, action)
			return
		}
	}
	if app.WantsJSON(r) {
		handleJSON(w, r)
		return
	}
	listPage(w, r)
}

// handleJSON answers the page's own data as JSON, for anything reading it as an
// endpoint rather than a page.
func handleJSON(w http.ResponseWriter, r *http.Request) {
	sess, _, err := auth.RequireSession(r)
	if err != nil {
		app.Unauthorized(w, r)
		return
	}
	if q := strings.TrimSpace(r.PostFormValue("q")); q != "" {
		app.RespondJSON(w, map[string]any{"query": q, "contacts": Find(sess.Account, q)})
		return
	}
	app.RespondJSON(w, map[string]any{"contacts": List(sess.Account)})
}

// handleAction adds or removes a contact and returns to the page.
func handleAction(w http.ResponseWriter, r *http.Request, action string) {
	sess, _, err := auth.RequireSession(r)
	if err != nil {
		app.RedirectToLogin(w, r)
		return
	}
	if !auth.ValidCSRF(r) {
		app.Forbidden(w, r, "Invalid CSRF token")
		return
	}

	var actErr error
	switch {
	case action == "":
		_, actErr = Add(sess.Account,
			r.FormValue("name"), r.FormValue("email"),
			r.FormValue("phone"), r.FormValue("note"))
	case strings.HasSuffix(action, "/delete"):
		actErr = Remove(sess.Account, strings.TrimSuffix(action, "/delete"))
	default:
		app.NotFound(w, r, "Unknown action")
		return
	}

	// A mistake someone can fix — a missing name, a bad address — belongs on the
	// page they came from, not on an error screen.
	dest := "/contacts"
	if actErr != nil {
		dest += "?error=" + neturl.QueryEscape(actErr.Error())
	}
	http.Redirect(w, r, dest, http.StatusSeeOther)
}

func listPage(w http.ResponseWriter, r *http.Request) {
	sess, _, err := auth.RequireSession(r)
	if err != nil {
		app.RedirectToLogin(w, r)
		return
	}

	auth.SetCSRFCookie(w, r)
	csrf := auth.CSRFToken(r)
	query := strings.TrimSpace(r.PostFormValue("q"))

	people := List(sess.Account)
	if query != "" {
		people = Find(sess.Account, query)
	}

	if r.Method == http.MethodGet && (r.URL.Query().Get("new") == "1" || r.URL.Query().Get("import") == "1") {
		title := "New contact"
		form := `<form method="POST" action="/contacts" class="form record-editor">` + app.CSRFField(csrf) + `<label class="field-label">Name<input name="name" autocomplete="name" required></label><label class="field-label">Email<input name="email" type="email" autocomplete="email"></label><label class="field-label">Phone<input name="phone" type="tel" autocomplete="tel"></label><label class="field-label">Note<input name="note"></label><div class="form-actions"><button type="submit">Add</button></div></form>`
		if r.URL.Query().Get("import") == "1" {
			title = "Import contacts"
			form = `<form method="POST" action="/contacts/import" enctype="multipart/form-data" class="form record-editor">` + app.CSRFField(csrf) + `<label class="field-label">CSV file<input type="file" name="file" accept=".csv,text/csv" required></label><p class="note">Google, Outlook or a CSV with Name, Email, Phone and Note columns. Up to 500 contacts.</p><div class="form-actions"><button type="submit">Import CSV</button></div></form>`
		}
		app.Respond(w, r, app.Response{Title: title, HTML: app.EditorPage("/contacts", "All contacts", form)})
		return
	}
	var b strings.Builder
	if msg := r.URL.Query().Get("error"); msg != "" {
		b.WriteString(app.Problem(msg))
	}
	b.WriteString(app.CollectionControls(app.SearchBar("/contacts", "Search by name or address", query, csrf), app.ActionLink("/contacts?new=1", "New contact")+`<a class="btn" href="/contacts?import=1">Import</a>`, ""))

	if len(people) == 0 {
		b.WriteString(`<div class="card"><p class="text-sm text-muted">`)
		if query != "" {
			b.WriteString(`Nobody matches “` + html.EscapeString(query) + `”. <a href="/contacts">Show everyone</a>.`)
		} else {
			b.WriteString(`No contacts yet. Add someone above, or tell the agent — ` +
				`“remember Sarah's email is sarah@example.com” — and it will.`)
		}
		b.WriteString(`</p></div>`)
	} else {
		b.WriteString(`<div class="table-scroll"><table class="data-table stacked contacts-table">`)
		b.WriteString(`<thead><tr><th>Name</th><th>Email</th><th>Phone</th><th>Note</th><th></th></tr></thead><tbody>`)
		for _, c := range people {
			// Classed cells, not positional ones: a phone renders this as a
			// block, the same way the files list does.
			fmt.Fprintf(&b, `<tr><td class="contact-name">%s</td>`, html.EscapeString(c.Name))
			mailLink := "—"
			if c.Email != "" {
				mailLink = composeLink(c.Email, csrf)
			}
			fmt.Fprintf(&b, `<td class="contact-meta" data-label="Email">%s</td><td class="contact-meta" data-label="Phone">%s</td><td class="contact-meta" data-label="Note">%s</td>`,
				mailLink, orDash(c.Phone), orDash(c.Note))

			fmt.Fprintf(&b, `<td><form class="form-action" method="POST" action="/contacts/%s/delete" onsubmit="return confirm('Remove %s?')">
  <input type="hidden" name="_csrf" value="%s">
  <button type="submit" class="link-button danger">Remove</button>
</form></td></tr>`,
				html.EscapeString(c.ID),
				html.EscapeString(strings.ReplaceAll(c.Name, "'", "\\'")),
				html.EscapeString(csrf))
		}
		b.WriteString(`</tbody></table></div>`)
	}
	b.WriteString(googleCard(r, sess.Account, query))
	app.Respond(w, r, app.Response{Title: "Contacts", Description: "Your address book", HTML: b.String()})
}

// composeLink opens the existing Inbox editor, never sends a message. Keep
// personal addresses out of query strings.
func composeLink(email, csrf string) string {
	return `<form method="POST" action="/inbox/new" class="form-action">` + app.CSRFField(csrf) +
		`<input type="hidden" name="to" value="` + html.EscapeString(email) + `"><input type="hidden" name="mode" value="email"><button class="link-button" name="action" value="compose">` + html.EscapeString(email) + `</button></form>`
}

func orDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "—"
	}
	return html.EscapeString(s)
}
