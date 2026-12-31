package mail

import (
	"context"
	"errors"
	"html"
	"net/http"
	"net/url"
	"strings"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/google"
)

const mailGmailURL = "/mail?view=gmail"
const gmailURL = "/inbox?view=gmail"

// GmailHandler renders an account-scoped memory cache. It never imports mail into threads or
// invokes an agent; opening a message does not mark it read at Google.
func GmailHandler(w http.ResponseWriter, r *http.Request) {
	gmailPage(w, r, gmailViews.search, gmailViews.read)
}

func gmailPage(w http.ResponseWriter, r *http.Request,
	search func(context.Context, string, string, string, int) (google.GmailPage, error),
	read func(context.Context, string, string) (google.GmailMessage, error)) {
	acc, ok := mailPreferencesSession(w, r)
	if !ok {
		return
	}
	w.Header().Set("Referrer-Policy", "no-referrer")
	var b strings.Builder
	base := gmailURL
	if r.URL.Path == "/mail" {
		base = mailGmailURL
		b.WriteString(mailTabs("settings"))
	} else {
		b.WriteString(app.InboxViewNavigation("/inbox", "mail"))
	}
	render := func() { app.Respond(w, r, app.Response{Title: "Gmail", HTML: b.String()}) }
	if !google.HasScope(acc.ID, google.GmailScope) {
		b.WriteString(`<p>Read recent Gmail messages here without importing them into Micro.</p>`)
		if google.Configured() {
			b.WriteString(`<a class="btn" href="` + SettingsURL + `#gmail">Connect Gmail</a>`)
		} else {
			b.WriteString(`<p>Google connections are not configured on this server.</p>`)
		}
		b.WriteString(`<p>Connecting also makes recent mail available to your assistant through the mail service. Reading here does not send messages to an AI provider.</p>`)
		render()
		return
	}
	b.WriteString(`<p>` + html.EscapeString(google.ConnectedEmail(acc.ID)) + ` · Read-only · Last seven days</p><p><a href="` + SettingsURL + `#gmail">Gmail settings</a></p><p class="text-muted">Reading here does not send mail to an AI provider or mark it read in Gmail.</p>`)
	ctx := r.Context()
	if id := r.URL.Query().Get("message"); id != "" {
		if len(id) > 2000 {
			app.BadRequest(w, r, "Message ID is too long")
			return
		}
		b.WriteString(`<p><a href="` + base + `">Back to Gmail</a></p>`)
		message, err := read(ctx, acc.ID, id)
		if errors.Is(err, errGmailLoading) {
			b.WriteString(`<p role="status">Loading message. <a href="` + base + `&amp;message=` + url.QueryEscape(id) + `">Refresh</a></p>`)
			render()
			return
		}
		if err != nil {
			b.WriteString(`<p role="alert">Could not read this message. Try again or check your Google connection in <a href="` + SettingsURL + `#gmail">Mail settings</a>.</p>`)
			render()
			return
		}
		subject := message.Subject
		if subject == "" {
			subject = "(No subject)"
		}
		b.WriteString(`<article class="record-card"><h2>` + html.EscapeString(subject) + `</h2><dl><dt>From</dt><dd>` + html.EscapeString(message.From) + `</dd><dt>To</dt><dd>` + html.EscapeString(message.To) + `</dd><dt>Date</dt><dd>` + html.EscapeString(message.Date) + `</dd></dl>`)
		// Plain escaped text only: no tracking pixels, remote images or active mail HTML.
		b.WriteString(`<div class="text">` + html.EscapeString(message.Text) + `</div>`)
		b.WriteString(`</article><p><a href="https://mail.google.com/" target="_blank" rel="noopener noreferrer">Open Gmail for the full message, attachments or replies</a></p>`)
		render()
		return
	}
	listURL := base
	inboxOnly := r.URL.Query().Get("folder") == "inbox"
	if inboxOnly {
		listURL += "&amp;folder=inbox"
	}
	query, page := "", ""
	if r.Method == http.MethodPost {
		query = strings.TrimSpace(r.PostFormValue("q"))
		page = r.PostFormValue("page")
	} else {
		page = r.URL.Query().Get("page")
	}
	if len(query) > 2000 || len(page) > 2000 {
		app.BadRequest(w, r, "Search is too long")
		return
	}
	csrf := app.CSRFField(auth.CSRFToken(r))
	b.WriteString(`<form method="POST" action="` + listURL + `" class="search-bar">` + csrf + `<input type="search" name="q" aria-label="Search Gmail" placeholder="Search recent Gmail" value="` + html.EscapeString(query) + `"><button type="submit">Search</button></form>`)
	providerQuery := query
	if inboxOnly {
		providerQuery = gmailInboxQuery
		if query != "" {
			providerQuery += " (" + query + ")"
		}
	}
	result, err := search(ctx, acc.ID, providerQuery, page, 20)
	if errors.Is(err, errGmailLoading) {
		if query == "" {
			b.WriteString(`<p role="status">Loading Gmail. <a href="` + listURL + `&amp;page=` + url.QueryEscape(page) + `">Refresh</a></p>`)
		} else {
			b.WriteString(`<p role="status">Loading Gmail. Submit your search again shortly.</p>`)
		}
		render()
		return
	}
	if err != nil {
		b.WriteString(`<p role="alert">Could not load Gmail. Try again or check your Google connection in <a href="` + SettingsURL + `#gmail">Mail settings</a>.</p>`)
		render()
		return
	}
	if len(result.Messages) == 0 {
		b.WriteString(`<p>No recent messages found.</p>`)
	}
	b.WriteString(`<div class="collection-list">`)
	for _, message := range result.Messages {
		subject := message.Subject
		if subject == "" {
			subject = "(No subject)"
		}
		b.WriteString(`<a class="collection-item" href="` + base + `&amp;message=` + url.QueryEscape(message.ID) + `"><div><strong>` + html.EscapeString(subject) + `</strong><div class="metadata-row"><span>` + html.EscapeString(message.From) + `</span><span>` + html.EscapeString(message.Date) + `</span></div></div></a>`)
	}
	b.WriteString(`</div>`)
	if result.NextPage != "" {
		if query == "" {
			b.WriteString(`<p><a href="` + listURL + `&amp;page=` + url.QueryEscape(result.NextPage) + `">Next page</a></p>`)
		} else {
			b.WriteString(`<form method="POST" action="` + listURL + `">` + csrf + `<input type="hidden" name="q" value="` + html.EscapeString(query) + `"><input type="hidden" name="page" value="` + html.EscapeString(result.NextPage) + `"><button type="submit">Next page</button></form>`)
		}
	}
	render()
}
