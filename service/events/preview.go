package events

import (
	"html"
	"mu/internal/app"
	"strings"
	"time"
)

// PreviewLimit bounds the Home overview and its provider reads.
const PreviewLimit = 3

// Preview is a compact, read-only overview of the owner's next events.
func Preview(owner string, external []External) string {
	if owner == "" {
		return ""
	}
	now := time.Now()
	rows := Agenda(Upcoming(owner), external, now, time.Time{})
	var b strings.Builder
	b.WriteString(`<div class="compact-list">`)
	count := 0
	for _, row := range rows {
		href, title, when, allDay := row.URL, row.Title, row.Start, row.AllDay
		label := when.Format("Mon 2 Jan, 15:04")
		stamp := ` data-event-time`
		if allDay {
			label = when.Format("Mon 2 Jan") + ", all day"
			stamp = ""
		}
		b.WriteString(`<a href="` + html.EscapeString(href) + `" class="link compact-list-item"><span>` + html.EscapeString(title) + `</span><small class="text-muted event-date"><time datetime="` + when.Format(time.RFC3339) + `"` + stamp + `>` + html.EscapeString(label) + `</time></small></a>`)
		count++
		if count == PreviewLimit {
			break
		}
	}
	if count == 0 {
		if CanConnectExternal() && !HasExternal(owner) {
			b.WriteString(`<p class="text-muted">See your Google Calendar here with read-only access.</p><a href="` + calendarSettingsURL + `" class="link compact-list-item">Connect Google Calendar</a>`)
		} else if !OverviewFresh(owner) {
			b.WriteString(`<p class="text-muted">Checking calendar…</p>`)
		} else {
			b.WriteString(`<p class="text-muted">No upcoming events.</p>`)
		}
	}
	b.WriteString(`</div>`)
	return app.PreviewCard("home-events-card", "Upcoming", "/events", b.String())
}
