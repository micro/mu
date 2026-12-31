package events

import (
	"fmt"
	"html"
	"mu/internal/origin"
	"strings"
)

func InviteMessage(e *Event) (string, string) {
	when := e.LocalTime().Format("Mon 2 Jan 2006, 15:04 MST")
	heading, subject := "Scheduled with Micro:", "Event: "
	if e.Sequence > 0 {
		heading, subject = "Schedule updated — this replaces the previous time:", "Updated event: "
	}
	body := fmt.Sprintf(`<p>%s</p><p class="status-icon"><strong>%s</strong><br>%s</p>`,
		heading, html.EscapeString(e.Title), html.EscapeString(when))
	if e.Note != "" {
		body += `<p>` + html.EscapeString(e.Note) + `</p>`
	}
	if e.Prompt != "" {
		body += `<p>At this time, Micro will attempt the following instruction and send the outcome to your inbox:</p><p>` + html.EscapeString(e.Prompt) + `</p>`
	} else {
		body += `<p>At this time, Micro will send a reminder to your subscribed devices. This does not schedule agent work.</p>`
	}
	if e.Repeat != "" {
		body += `<p>Repeats: ` + html.EscapeString(e.Repeat) + `</p>`
	}
	body += `<p><a href="` + html.EscapeString(strings.TrimRight(origin.Self(), "/")+"/events?id="+e.ID) + `">View schedule</a></p>`
	body += `<p class="text-muted text-sm">You can add a copy to your calendar using the attached invite. Changes in that calendar do not change Micro's schedule.</p>`
	return subject + e.Title, body
}
