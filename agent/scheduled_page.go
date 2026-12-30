package agent

import (
	"html"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/service/events"
	"net/http"
	"net/url"
	"strings"
)

const scheduleBack = `<a href="/work?view=scheduled">Scheduled tasks</a>`

func scheduledHandler(w http.ResponseWriter, r *http.Request) {
	ScheduledUpdates(w, r, "")
}

// ScheduledUpdates keeps the same account checks for Studio and legacy links.
func ScheduledUpdates(w http.ResponseWriter, r *http.Request, header string) {
	_, acc, err := auth.RequireSession(r)
	if err != nil {
		app.RedirectToLogin(w, r)
		return
	}
	if (r.Method == http.MethodGet && r.URL.Query().Get("new") == "1") || (r.Method == http.MethodPost && (r.FormValue("action") == "create-schedule" || r.FormValue("action") == "cancel-schedule" || r.FormValue("action") == "update-schedule")) {
		customScheduleHandler(w, r, acc, header)
		return
	}
	if r.Method == http.MethodPost {
		switch r.FormValue("action") {
		case "brief-schedule":
			briefScheduleHandler(w, r)
		case "checkin-schedule":
			checkinScheduleHandler(w, r)
		case "moment-schedule":
			invitationScheduleHandler(w, r, "moment")
		case "research-schedule":
			researchScheduleHandler(w, r)
		default:
			app.BadRequest(w, r, "Unknown scheduled action")
		}
		return
	}
	if r.Method != http.MethodGet {
		app.MethodNotAllowed(w, r)
		return
	}
	if app.WantsJSON(r) {
		app.RespondJSON(w, map[string]any{"brief": Brief(acc.ID), "checkin": Checkin(acc.ID), "moment": Moment(acc.ID), "research": Research(acc.ID)})
		return
	}
	auth.SetCSRFCookie(w, r)
	token := auth.CSRFToken(r)
	if id := r.URL.Query().Get("event"); id != "" {
		var content string
		switch id {
		case "brief":
			content = briefPeriodHTML(acc.ID, token, "morning")
		case "checkin":
			content = checkinHTML(acc.ID, token)
		case "moment":
			content = momentHTML(acc.ID, token)
		case "research":
			content = `<section class="section-card section-stack"><h2>Evening Digest</h2>` + researchHTML(acc.ID, token) + `</section>`
		default:
			customScheduleHandler(w, r, acc, header)
			return
		}
		body := `<div class="page-stack">` + scheduleBack + content + `</div>`
		app.Respond(w, r, app.Response{Title: "Scheduled task", HTML: header + body})
		return
	}
	body := `<div class="page-stack">` + app.PageControls("", "", `<div class="form-actions"><a href="/studio?view=workflows">Workflows</a><a class="btn" href="/work?view=scheduled&amp;new=1">New task</a></div>`)
	scheduled, suggested := taskCards(acc.ID)
	body += scheduled + WorkflowRunsHTML(acc.ID, token) + suggested + "</div>"
	app.Respond(w, r, app.Response{Title: "Scheduled tasks", HTML: header + body})
}

func taskCards(owner string) (string, string) {
	scheduled, suggested := customScheduleCards(owner), ""
	for _, item := range []struct {
		id, title, description string
		event                  *events.Event
	}{
		{"brief", "Morning Brief", "Your day, useful headlines and a reminder.", Brief(owner)},
		{"checkin", "Daily Checkin", "How's it going?", Checkin(owner)},
		{"moment", "Take a break", "An invitation to pause, stretch or step outside", Moment(owner)},
		{"research", "Evening Digest", "Tomorrow’s calendar and the day’s blog digests.", Research(owner)},
	} {
		card := scheduleCard(item.id, item.title, item.description, item.event)
		if item.event == nil {
			suggested += card
		} else {
			scheduled += card
		}
	}
	if scheduled != "" {
		scheduled = `<section class="section-stack"><h2>Your scheduled tasks</h2><div class="collection-list">` + scheduled + "</div></section>"
	}
	if suggested != "" {
		suggested = `<section class="section-stack"><h2>Suggested tasks</h2><div class="card-grid">` + suggested + "</div></section>"
	}
	return scheduled, suggested
}

func scheduleCard(id, title, description string, e *events.Event) string {
	status := "Not scheduled"
	if e != nil {
		status = e.LocalTime().Format("Mon 2 Jan, 15:04 MST")
		if e.Repeat != "" {
			status = strings.Title(e.Repeat) + " at " + e.LocalTime().Format("15:04")
		}
		if e.Paused {
			status = "Disabled"
		}
	}
	anchor := id
	if id == "brief" {
		anchor = "morning-brief"
	}
	return `<a id="` + html.EscapeString(anchor) + `" class="record-card section-stack" href="/work?view=scheduled&amp;event=` + url.QueryEscape(id) + `"><h2>` + html.EscapeString(title) + `</h2><p>` + html.EscapeString(description) + `</p><p class="text-muted">` + html.EscapeString(status) + `</p></a>`
}

// WorkflowRunsHTML lists only the owner's runs and links to the original
// workflow handler for authenticated cancel and dismiss operations.
func WorkflowRunsHTML(owner, token string) string {
	const workflowURL = "/studio?view=workflows"
	var b strings.Builder
	b.WriteString(`<section class="record-card"><div class="section-card-head"><h2>Runs and schedules</h2><a href="/inbox">Inbox</a></div>`)
	count := 0
	for _, item := range events.List(owner) {
		if item.Kind != WorkflowScheduleKind || item.WorkflowHidden {
			continue
		}
		count++
		status := item.LocalTime().Format("Mon 2 Jan, 15:04 MST")
		if item.Repeat != "" {
			status += " · " + item.Repeat
		}
		if item.Paused {
			status = "Paused"
		} else if item.Fired {
			status = "Dispatched"
		} else {
			status = "Next: " + status
		}
		switch item.WorkflowState {
		case "queued":
			if item.WorkflowStart.IsZero() && !item.Paused {
				status = "Queued · Result will arrive in Inbox"
			}
		case "running":
			status += " · Running"
		case "delivered":
			status += " · Result in Inbox"
		case "failed":
			status += " · Failed — see Inbox"
		case "delivery failed":
			status += " · Delivery failed"
		}
		if !item.WorkflowLastRun.IsZero() && item.Repeat != "" {
			status += " · Last run " + item.WorkflowLastRun.In(item.LocalTime().Location()).Format("Mon 2 Jan, 15:04 MST")
		}
		b.WriteString(`<div id="run-` + html.EscapeString(item.ID) + `" class="list-row" role="status" style="scroll-margin-top:6rem"><div class="grow"><strong>` + html.EscapeString(item.Title) + `</strong><div class="text-muted text-sm">` + html.EscapeString(status) + `</div></div>`)
		if !item.Paused && !item.Fired {
			b.WriteString(`<form method="post" action="` + workflowURL + `">` + app.CSRFField(token) + `<input type="hidden" name="id" value="` + html.EscapeString(item.ID) + `"><button type="submit" name="action" value="cancel">Cancel</button></form>`)
		} else if item.Paused || item.WorkflowState == "delivered" || item.WorkflowState == "failed" || item.WorkflowState == "delivery failed" {
			if item.WorkflowState != "running" {
				b.WriteString(`<form method="post" action="` + workflowURL + `">` + app.CSRFField(token) + `<input type="hidden" name="id" value="` + html.EscapeString(item.ID) + `"><button type="submit" name="action" value="dismiss">Dismiss</button></form>`)
			}
		}
		b.WriteString(`</div>`)
	}
	if count == 0 {
		b.WriteString(`<p>No workflow runs yet.</p>`)
	}
	return b.String() + "</section>"
}
