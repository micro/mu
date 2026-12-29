package notify

// The page: what you were told, and what you can be told on.
//
// The control that turns notifications on stays on /account. That is not an
// oversight: subscribing is proving a device is yours and agreeing to be
// interrupted on it, which is the same category as verifying a phone number,
// and /account is where this product keeps the things you prove. What was
// missing is the other half — a place to see what has actually been sent.
//
// Notifications are the one message this product sends that leaves no copy.
// Mail is in the mailbox, a text is in the record, an answer is in the thread;
// a push disappeared into the handset and, if it never arrived, into nothing at
// all. So "did the thing I set up ever fire" and "what keeps waking me" had no
// answer anywhere. This is the answer.

import (
	"html"
	"net/http"
	"strings"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/push"
)

// Handler serves /notify.
func Handler(w http.ResponseWriter, r *http.Request) {
	sess, _, err := auth.RequireSession(r)
	if err != nil {
		app.RedirectToLogin(w, r)
		return
	}
	who := sess.Account
	notice := ""
	if r.Method == http.MethodPost {
		r.Body = http.MaxBytesReader(w, r.Body, 8192)
		if err := r.ParseForm(); err != nil {
			app.BadRequest(w, r, "Invalid notification")
			return
		}
		if !auth.StrictCSRF(r) {
			app.Forbidden(w, r, "Invalid CSRF token")
			return
		}
		if err := auth.CheckPostRate(who); err != nil {
			app.Error(w, r, 429, "Please wait before sending again")
			return
		}
		title, body := strings.TrimSpace(r.FormValue("title")), r.FormValue("body")
		if len(title) > 120 || len(body) > bodyLimit {
			app.BadRequest(w, r, "Notification is too long")
			return
		}
		if err := Send(who, title, body, "/notify", "you"); err != nil {
			notice = `<p class="text-error" role="alert">` + html.EscapeString(err.Error()) + `</p>`
		} else {
			http.Redirect(w, r, "/notify?sent=1", http.StatusSeeOther)
			return
		}
	} else if r.Method != http.MethodGet {
		app.MethodNotAllowed(w, r)
		return
	}
	if r.URL.Query().Get("sent") == "1" {
		notice = `<p role="status">Notification sent to your registered devices.</p>`
	}

	sent := History(who, 50)
	devices := Devices(who)

	if app.WantsJSON(r) {
		app.RespondJSON(w, map[string]any{
			"public_key": push.PublicKey(), "reachable": Reachable(who), "devices": devices, "sent": sent,
		})
		return
	}

	var b strings.Builder

	if !push.Configured() {
		b.WriteString(`<div class="card"><h3>Not set up</h3>` +
			`<p class="text-sm text-muted">This instance cannot send notifications: it has no ` +
			`push keys. They are minted on first use and stored, so this usually means the ` +
			`settings store is not writable.</p></div>`)
		app.Respond(w, r, app.Response{Title: "Notifications",
			Description: "Reach yourself when you are not looking at the page", HTML: b.String()})
		return
	}

	if r.URL.Query().Get("new") == "1" || (r.Method == http.MethodPost && notice != "") {
		auth.SetCSRFCookie(w, r)
		form := notice + `<form method="POST" action="/notify" class="form record-editor">` + app.CSRFField(auth.CSRFToken(r)) + `<label class="field-label">Title<input name="title" required maxlength="120" value="` + html.EscapeString(r.PostFormValue("title")) + `"></label><label class="field-label">Message<textarea name="body" rows="3" maxlength="300">` + html.EscapeString(r.PostFormValue("body")) + `</textarea></label><div class="form-actions"><button type="submit">Send to my devices</button></div><p class="note">For text messages, use <a href="/sms">SMS</a>.</p></form>`
		app.Respond(w, r, app.Response{Title: "New notification", HTML: app.EditorPage("/notify", "All notifications", form)})
		return
	}
	b.WriteString(app.CollectionControls("", app.ActionLink("/notify?new=1", "New"), ""))
	b.WriteString(notice)
	b.WriteString(push.Card(r, who, "Settings"))

	b.WriteString(historyCard(sent))

	app.Respond(w, r, app.Response{Title: "Notifications",
		Description: "Reach yourself when you are not looking at the page", HTML: b.String()})
}

// historyCard is what has been sent, newest first.
func historyCard(sent []push.Sent) string {
	var b strings.Builder
	b.WriteString(`<div class="card"><h3>History</h3>`)

	if len(sent) == 0 {
		b.WriteString(`<p class="text-sm text-muted">Nothing yet. Mail arriving and a reminder ` +
			`firing send one, and so does an agent that has been asked to tell you something.</p>`)
		b.WriteString(`</div>`)
		return b.String()
	}

	b.WriteString(`<ul class="notify-list">`)
	for _, s := range sent {
		b.WriteString(`<li class="notify-item">`)
		b.WriteString(`<div class="notify-head">`)
		title := html.EscapeString(s.Title)
		if s.URL != "" {
			title = `<a href="` + html.EscapeString(s.URL) + `">` + title + `</a>`
		}
		b.WriteString(`<span class="notify-title">` + title + `</span>`)
		if s.From != "" {
			b.WriteString(`<span class="notify-from">` + html.EscapeString(s.From) + `</span>`)
		}
		b.WriteString(`<span class="notify-when">` + html.EscapeString(app.TimeAgo(s.At)) + `</span>`)
		b.WriteString(`</div>`)
		if s.Body != "" {
			b.WriteString(`<div class="notify-body">` + html.EscapeString(s.Body) + `</div>`)
		}
		// A notification that failed is the whole reason this list exists, so it
		// says so rather than looking identical to one that arrived.
		if !s.OK {
			why := s.Error
			if why == "" {
				why = "it was not delivered"
			}
			b.WriteString(`<div class="notify-bad">Not delivered: ` + html.EscapeString(why) + `</div>`)
		} else {
			// What the device said, which is the half that used to be dark.
			//
			// "Accepted by the push service" is where this stopped, and it
			// cannot distinguish a notification the handset showed from one it
			// never woke up for — the two look identical from the server, and
			// the difference is the whole question. The service worker posts a
			// receipt now. Three states, and each sends you somewhere
			// different: shown, woke-but-could-not, and silence.
			switch {
			case s.Got.IsZero():
				b.WriteString(`<div class="notify-wait">Accepted by the push service. ` +
					`This device has not reported picking it up — either it has not woken ` +
					`yet, or it never will.</div>`)
			case s.Shown:
				b.WriteString(`<div class="notify-got">Shown on your device ` +
					html.EscapeString(app.TimeAgo(s.Got)) + `.</div>`)
			default:
				why := s.Why
				if why == "" {
					why = "it did not say why"
				}
				b.WriteString(`<div class="notify-bad">Your device woke up and could not ` +
					`show it: ` + html.EscapeString(why) + `</div>`)
			}
		}
		b.WriteString(`</li>`)
	}
	b.WriteString(`</ul></div>`)
	return b.String()
}
