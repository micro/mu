package events

import (
	"html"
	"net/http"
	"net/url"
	"strings"
	"time"

	"mu/internal/app"
)

func eventURL(id string) string { return "/events?id=" + url.QueryEscape(id) }

func validInboxSource(source string) bool {
	u, err := url.ParseRequestURI(source)
	return err == nil && !u.IsAbs() && !strings.Contains(source, "#") && u.Path == "/inbox" && u.Query().Get("id") != ""
}

// Only navigation URLs are accepted from an external calendar.
func externalURL(e External) string {
	u, err := url.Parse(e.URL)
	if err == nil && u.Scheme == "https" && u.Host != "" {
		return u.String()
	}
	return "/events"
}

func ownedEvent(owner, id string) *Event {
	mu.RLock()
	defer mu.RUnlock()
	e := events[id]
	if e == nil || e.Owner != owner {
		return nil
	}
	copy := *e
	return &copy
}

func detailHandler(w http.ResponseWriter, r *http.Request, owner, id string) {
	e := ownedEvent(owner, id)
	if e == nil {
		http.NotFound(w, r)
		return
	}
	body := `<div class="page-col page-stack"><article class="card page-stack"><p><time datetime="` + e.When.Format(time.RFC3339) + `" data-event-time>` + html.EscapeString(e.When.Format("Mon 2 Jan, 15:04")) + `</time></p>`
	if e.Prompt != "" {
		body += `<p>Micro will attempt this instruction at the scheduled time and deliver the outcome:</p><div class="pre-wrap">` + html.EscapeString(e.Prompt) + `</div>`
	} else {
		body += `<p>A reminder will appear in Inbox and on your subscribed devices.</p>`
	}
	if e.Note != "" {
		body += `<div class="pre-wrap">` + html.EscapeString(e.Note) + `</div>`
	}
	if validInboxSource(e.Source) {
		body += `<p><a class="link" href="` + html.EscapeString(e.Source) + `">View source conversation</a></p>`
	}
	if e.Repeat != "" {
		body += `<p>Repeats: ` + html.EscapeString(e.Repeat) + `</p>`
	}
	body += `<a class="btn" href="` + html.EscapeString(GoogleCalendarURL(e.Title, e.When, e.Note)) + `" target="_blank" rel="noopener">Add to calendar</a></article><a class="link" href="/events">All events</a></div>`
	app.Respond(w, r, app.Response{Title: e.Title, HTML: body})
}
