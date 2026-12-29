package events

import (
	"fmt"
	"html"
	"net/http"
	"sort"
	"strings"
	"time"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/google"
)

const calendarSettingsURL = "/events?view=settings"

// Handler serves the /events page: schedule a reminder, see what's upcoming,
// and cancel. GET with an Accept: application/json header returns the caller's
// upcoming events as JSON.
func Handler(w http.ResponseWriter, r *http.Request) {
	handler(w, r, nil)
}

// HandlerWithDraft serves Events with a source handoff already validated by
// the product server. Keeping thread lookup out of the Events service preserves
// the service boundary: Events owns schedules; the server composes Inbox with
// the editor.
func HandlerWithDraft(w http.ResponseWriter, r *http.Request, draft *Draft) {
	handler(w, r, draft)
}

func handler(w http.ResponseWriter, r *http.Request, draft *Draft) {
	sess, _ := auth.TrySession(r)
	if sess == nil {
		http.Redirect(w, r, "/login?next=/events", http.StatusSeeOther)
		return
	}
	owner := sess.Account

	if r.Method == http.MethodPost {
		if !auth.StrictCSRF(r) {
			app.Forbidden(w, r, "Invalid form token")
			return
		}
		switch r.FormValue("action") {
		case "calendars":
			if err := google.SetCalendars(owner, r.PostForm["calendars"]); err != nil {
				http.Redirect(w, r, calendarSettingsURL+"&calendar=failed", http.StatusSeeOther)
				return
			}
			http.Redirect(w, r, calendarSettingsURL+"&calendar=saved", http.StatusSeeOther)
			return
		case "calendar-reminders":
			status := "reminders-saved"
			if err := google.SetCalendarReminders(owner, r.PostFormValue("enabled") == "yes"); err != nil {
				status = "failed"
			}
			http.Redirect(w, r, calendarSettingsURL+"&calendar="+status, http.StatusSeeOther)
			return
		case "cancel":
			Cancel(owner, r.FormValue("id"))
		case "create":
			when, err := parseWhen(r.FormValue("when"))
			if err != nil {
				app.BadRequest(w, r, "Enter a valid date and time")
				return
			}
			var event *Event
			if draft != nil {
				event, err = CreateWithSource(owner, r.FormValue("title"), when, r.FormValue("note"), draft.SourceURL)
			} else {
				event, err = Create(owner, r.FormValue("title"), when, r.FormValue("note"))
			}
			if err != nil {
				app.BadRequest(w, r, err.Error())
				return
			}
			http.Redirect(w, r, eventURL(event.ID), http.StatusSeeOther)
			return
		}
		http.Redirect(w, r, "/events", http.StatusSeeOther)
		return
	}

	if strings.Contains(r.Header.Get("Accept"), "application/json") {
		if id := r.URL.Query().Get("id"); id != "" {
			e := ownedEvent(owner, id)
			if e == nil {
				app.RespondError(w, 404, "Event not found")
				return
			}
			app.RespondJSON(w, []*Event{e})
			return
		}
		app.RespondJSON(w, Upcoming(owner))
		return
	}

	if id := r.URL.Query().Get("id"); id != "" {
		detailHandler(w, r, owner, id)
		return
	}
	csrf := auth.CSRFToken(r)
	var b strings.Builder

	if r.URL.Query().Get("view") == "settings" {
		status := r.URL.Query().Get("calendar")
		if status == "" {
			status = r.URL.Query().Get("connection")
		}
		body := `<div class="page-col page-stack"><div class="form-actions"><a href="/events">All events</a></div>` +
			calendarCard(owner, status, csrf) + `<p>Reminders you schedule in Micro appear in Inbox and on subscribed devices.</p></div>`
		app.Respond(w, r, app.Response{Title: "Calendar settings", HTML: body})
		return
	}

	if r.URL.Query().Get("new") == "1" {
		app.Respond(w, r, app.Response{Title: "New event", HTML: eventForm(csrf, draft)})
		return
	}
	b.WriteString(`<div class="page-col page-stack">` + app.PageControls(Spec.Description, "", `<div class="form-actions"><a class="btn btn-primary" href="/events?new=1">New event</a><a class="link-button" href="`+calendarSettingsURL+`">Calendar settings</a></div>`))

	up := Upcoming(owner)
	ext := Overview(owner, 0)

	if len(up) == 0 && len(ext) == 0 {
		b.WriteString(`<p class="record-card text-muted text-base">Nothing scheduled. Choose New to add an event, or ask the agent: <em>"remind me to call the dentist tomorrow at 3pm"</em>.</p>`)
	} else {
		b.WriteString(`<h3>Upcoming</h3>`)
		b.WriteString(`<div class="compact-list event-list">`)
		for _, row := range mergedRows(up, ext) {
			if row.Event != nil {
				if row.Event.Kind == "" {
					b.WriteString(eventRow(row.Event, csrf))
				}
			} else {
				b.WriteString(externalRow(row.External))
			}
		}
		b.WriteString(`</div>`)
	}

	b.WriteString(`</div>`)

	app.Respond(w, r, app.Response{Title: "Events", Description: "Your scheduled reminders and events", HTML: b.String()})
}

func eventRow(e *Event, csrf string) string {
	note := ""
	if e.Note != "" {
		note = `<div class="text-xs text-muted">` + html.EscapeString(e.Note) + `</div>`
	}
	return fmt.Sprintf(`<div class="list-row event-row">
<div class="grow">
  <a class="text-base no-underline" href="%s">%s</a>
  <div class="metadata-row">%s</div>
  %s
</div>
<a href="%s" target="_blank" rel="noopener" class="btn">Add to calendar</a>
<form method="POST" action="/events" class="form-action m-0">
  <input type="hidden" name="_csrf" value="%s">
  <input type="hidden" name="action" value="cancel">
  <input type="hidden" name="id" value="%s">
  <button type="submit" title="Cancel" class="btn-quiet">&times;</button>
</form>
</div>`,
		html.EscapeString(eventURL(e.ID)),
		html.EscapeString(e.Title),
		e.When.Local().Format("Mon 2 Jan, 15:04"),
		note,
		html.EscapeString(GoogleCalendarURL(e.Title, e.When, e.Note)),
		html.EscapeString(csrf),
		html.EscapeString(e.ID),
	)
}

// row is one line of the upcoming list, from either calendar.
type row struct {
	When     time.Time
	Event    *Event
	External External
}

// mergedRows interleaves both calendars in time order, which is the only order
// a day happens in. Two separate lists would have left the reader doing the
// merge, and the merge is the whole point of attaching one.
func mergedRows(up []*Event, ext []External) []row {
	rows := make([]row, 0, len(up)+len(ext))
	for _, e := range up {
		rows = append(rows, row{When: e.When, Event: e})
	}
	for _, x := range ext {
		rows = append(rows, row{When: x.Start, External: x})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].When.Before(rows[j].When) })
	return rows
}

// externalRow renders an entry Mu does not own: no cancel button, because Mu
// cannot cancel it, and a source label so nobody reads it as something Mu
// scheduled.
func externalRow(x External) string {
	when := x.Start.Local().Format("Mon 2 Jan, 15:04")
	if x.AllDay {
		when = x.Start.Local().Format("Mon 2 Jan") + ", all day"
	}
	where := ""
	if x.Location != "" {
		where = `<div class="text-xs text-muted">` + html.EscapeString(x.Location) + `</div>`
	}
	source := x.Source
	if source == "" {
		source = ExternalName
	}
	return fmt.Sprintf(`<div class="list-row event-row">
<div class="grow">
  <a class="text-base no-underline" href="%s">%s</a>
  <div class="metadata-row">%s</div>
  %s
</div>
<span class="text-xs text-muted">%s</span>
</div>`, html.EscapeString(externalURL(x)), html.EscapeString(x.Title), html.EscapeString(when), where, html.EscapeString(source))
}

func calendarCard(owner, status, csrf string) string {
	if !CanConnectExternal() {
		return `<p class="text-muted">Google Calendar connections are unavailable on this server.</p>`
	}

	note := ""
	switch status {
	case "reminders-saved":
		note = `<p class="notice ok">Reminder settings saved.</p>`
	case "saved":
		note = `<p class="notice ok">Calendar selection saved.</p>`
	case "connected":
		note = `<p class="notice ok">Connected. Your calendar is now included in what's scheduled and when you're free.</p>`
	case "disconnected":
		note = `<p class="text-sm text-muted m-0 mb-2">Disconnected. The access was revoked at Google and forgotten here.</p>`
	case "declined":
		note = `<p class="text-sm text-muted m-0 mb-2">No calendar access granted — nothing changed.</p>`
	case "failed":
		note = `<p class="notice bad">That didn't complete. Try again.</p>`
	}

	var b strings.Builder
	b.WriteString(`<div class="card">`)
	b.WriteString(note)

	if HasExternal(owner) {
		who := ""
		if ExternalAccount != nil {
			if e := ExternalAccount(owner); e != "" {
				who = " (" + html.EscapeString(e) + ")"
			}
		}
		b.WriteString(`<h4 class="m-0 mb-2 text-base">` + html.EscapeString(ExternalName) + who + `</h4>`)
		b.WriteString(`<p class="text-sm text-secondary m-0 mb-3">Read-only. Micro can see what's on it, and cannot change it.</p>`)
		b.WriteString(calendarsHTML(owner, csrf))
		checked := ""
		if google.CalendarReminders(owner) {
			checked = " checked"
		}
		b.WriteString(`<form method="POST" action="/events" class="form page-section"><input type="hidden" name="_csrf" value="` + html.EscapeString(csrf) +
			`"><input type="hidden" name="action" value="calendar-reminders"><label class="check-label"><input type="checkbox" name="enabled" value="yes"` + checked +
			`><span>Send upcoming Google Calendar events to Inbox</span></label><p class="text-sm text-muted">Micro checks the selected calendars and sends a reminder shortly before timed events.</p><div class="form-actions"><button type="submit">Save reminders</button><a href="/account?view=google-access#google-access">Manage Google access</a></div></form>`)
	} else {
		b.WriteString(`<h4 class="m-0 mb-2 text-base">Connect your ` + html.EscapeString(ExternalName) + `</h4>`)
		b.WriteString(`<p class="text-sm text-secondary m-0 mb-3">Right now "when am I free" only counts what you scheduled here. Connect Google Calendar and choose which calendars to include. Read-only — Micro can see what's on it, and cannot change it.</p>`)
		b.WriteString(`<a href="/oauth2/google/calendar" class="btn">Connect ` + html.EscapeString(ExternalName) + `</a>`)
	}
	b.WriteString(`</div>`)
	return b.String()
}
