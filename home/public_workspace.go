package home

import (
	"encoding/json"
	"html"
	"net/url"
	"sort"
	"strings"
	"time"

	"mu/agent/brief"
	"mu/agent/digest"

	"mu/internal/app"
	"mu/internal/userdb"
	"mu/service/apps"
	"mu/service/blog"
	"mu/service/events"
	"mu/service/news"
)

type publicItem struct {
	Title, Label, URL string
	At                time.Time
}
type publicSnapshot struct {
	Edition                                  brief.Entry
	Upcoming, Inbox, Work, Recent, Headlines []publicItem
}

func publicHomeSnapshot(id string) publicSnapshot {
	now := time.Now()
	var s publicSnapshot
	s.Edition, _ = brief.PublicEdition(id)
	if brief.Writing() {
		s.Work = append(s.Work, publicItem{"World brief", "Writing", "/?view=feed", time.Time{}})
	} else if s.Edition.Text != "" {
		s.Work = append(s.Work, publicItem{"World brief", "Published", "/?view=feed#guest-today", s.Edition.Written})
	}
	for _, e := range events.PublicUpcoming(now) {
		item := publicItem{e.Title, "Launch estimate", e.URL, e.Start}
		if e.AllDay {
			date := e.Start.Format("2 Jan")
			switch e.Start.Sub(now.UTC().Truncate(24 * time.Hour)) {
			case 0:
				date = "Today"
			case 24 * time.Hour:
				date = "Tomorrow"
			}
			item.Label = date + " · " + e.Source
			if e.Location != "" {
				item.Label += " · " + e.Location
			}
			item.At = time.Time{}
		}
		s.Upcoming = append(s.Upcoming, item)
	}
	for _, p := range news.PreviewPosts(news.GetFeed(), now, 3) {
		link := p.URL
		if p.ID != "" {
			link = "/news?id=" + url.QueryEscape(p.ID)
		}
		s.Headlines = append(s.Headlines, publicItem{p.Title, "News", link, p.PostedAt})
	}
	daily := digest.Today()
	for _, p := range blog.PublicEntries("", "", 24, false) {
		item := publicItem{p.Title, "Post", p.URL, p.Updated}
		s.Recent = append(s.Recent, item)
		if daily != nil && p.ID == daily.ID {
			item.Label = "Daily digest"
			s.Inbox = append(s.Inbox, item)
			s.Work = append(s.Work, publicItem{p.Title, "Published", p.URL, p.Published})
		} else if strings.EqualFold(strings.TrimSpace(p.Tags), "announcement") {
			s.Inbox = append(s.Inbox, item)
		}
	}
	var release publicItem
	for _, a := range apps.Public() {
		if !CatalogueApp(a) || a.Unlisted {
			continue
		}
		at := a.UpdatedAt
		if at.IsZero() {
			at = a.CreatedAt
		}
		if !at.IsZero() {
			item := publicItem{a.Name, "App", "/apps/" + url.PathEscape(a.Slug), at}
			s.Recent = append(s.Recent, item)
			if at.After(release.At) && now.Sub(at) < 7*24*time.Hour && !at.After(now) {
				release = item
				release.Label = "App updated"
			}
		}
	}
	if release.Title != "" {
		s.Work = append(s.Work, release)
	}
	records, _ := userdb.ListVisible(apps.StudioRequestsNamespace, "", "posts", "public", nil, "", "desc", 12, apps.StudioRequestVisibility(""))
	for _, r := range records {
		title, _ := r.Data["title"].(string)
		if !r.Public || title == "" {
			continue
		}
		closed, _ := r.Data["closed"].(bool)
		link := "/studio?view=requests&request=" + url.QueryEscape(r.ID)
		state := "Open request"
		if closed {
			state = "Closed request"
		}
		item := publicItem{title, state, link, r.Updated}
		if item.At.IsZero() {
			item.At = r.Created
		}
		s.Recent = append(s.Recent, item)
		s.Inbox = append(s.Inbox, item)

	}
	if !s.Edition.Written.IsZero() && s.Edition.Text != "" {
		s.Recent = append(s.Recent, publicItem{"World brief", "Brief", "/?view=feed#guest-today", s.Edition.Written})
	}
	s.Recent = append(s.Recent, s.Headlines...)
	s.Recent = recentUpdates(s.Recent, now)
	sort.SliceStable(s.Inbox, func(i, j int) bool { return s.Inbox[i].At.After(s.Inbox[j].At) })
	s.Inbox = s.Inbox[:min(3, len(s.Inbox))]
	return s
}

// Choose one recent update per source before filling spare slots by date.
func recentUpdates(rows []publicItem, now time.Time) []publicItem {
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].At.After(rows[j].At) })
	seen, used := map[string]bool{}, map[string]bool{}
	var out, extra []publicItem
	for _, r := range rows {
		if r.At.After(now) || r.At.IsZero() || r.Title == "" || r.URL == "" || seen[r.URL] {
			continue
		}
		seen[r.URL] = true
		source := r.Label
		if source == "Open request" || source == "Closed request" {
			source = "Request"
		}
		if used[source] || now.Sub(r.At) > 7*24*time.Hour {
			if len(extra) < 3 {
				extra = append(extra, r)
			}
			continue
		}
		out = append(out, r)
		used[source] = true
		if len(out) == 3 {
			return out
		}
	}
	out = append(out, extra[:min(len(extra), 3-len(out))]...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.After(out[j].At) })
	return out
}

func guestContext(id string) string {
	s := publicHomeSnapshot(id)
	// Only the rendered, public projection. Never include the raw feed or an account.
	if len(s.Edition.Stories) > 3 {
		s.Edition.Stories = s.Edition.Stories[:3]
	}
	b, _ := json.Marshal(s)
	runes := []rune(string(b))
	return string(runes[:min(6000, len(runes))])
}

func publicRows(rows []publicItem) string {
	var b strings.Builder
	for _, r := range rows {
		label := r.Label
		if !r.At.IsZero() {
			label += " · " + r.At.UTC().Format("2 Jan 15:04 UTC")
		}
		b.WriteString(`<a class="collection-item" href="` + html.EscapeString(r.URL) + `"><span class="collection-title">` + html.EscapeString(r.Title) + `</span><span class="collection-preview">` + html.EscapeString(label) + `</span></a>`)
	}
	return b.String()
}
func (s publicSnapshot) briefCard() string {
	e := s.Edition
	if strings.TrimSpace(e.Text) == "" {
		return ""
	}
	var b strings.Builder
	b.WriteString(`<div id="guest-today"><p class="home-summary">` + html.EscapeString(e.Text) + `</p><small class="text-muted">World brief · ` + e.Written.UTC().Format("2 Jan 15:04 UTC") + `</small>`)
	if len(e.Stories) > 0 {
		b.WriteString(`<details><summary>Read more</summary>`)
		for _, story := range e.Stories {
			b.WriteString("<p><strong>" + html.EscapeString(story.Title) + "</strong> " + html.EscapeString(story.Detail) + "</p>")
			for _, src := range story.Sources {
				u, err := url.Parse(src)
				if err == nil && u.Hostname() != "" && u.User == nil && (u.Scheme == "http" || u.Scheme == "https") {
					b.WriteString(`<a rel="noreferrer" href="` + html.EscapeString(src) + `">` + html.EscapeString(u.Hostname()) + `</a> `)
				}
			}
		}
		b.WriteString("</details>")
	}
	return app.SectionCard("guest-brief", "Brief", "", b.String()+"</div>")
}

func (s publicSnapshot) recent() string {
	if len(s.Recent) == 0 {
		return `<div id="guest-recent" hidden></div>`
	}
	return app.PreviewCard("guest-recent", "Recent", "/?view=feed", publicRows(s.Recent))
}

func (s publicSnapshot) cards() string {
	var b strings.Builder
	b.WriteString(`<div id="guest-live">`)
	add := func(key, title, href string, rows []publicItem) {
		if len(rows) > 0 {
			b.WriteString(app.PreviewCard("guest-"+key, title, href, publicRows(rows)))
		}
	}
	if len(s.Upcoming) > 0 {
		b.WriteString(app.SectionCard("guest-upcoming", "Upcoming", "", `<div class="preview-rows">`+publicRows(s.Upcoming)+`</div>`))
	}
	add("inbox", "Inbox", "/studio?view=requests", s.Inbox)
	add("work", "Work", "/?view=studio", s.Work)
	if b.Len() == len(`<div id="guest-live">`) {
		b.WriteString(app.PreviewCard("guest-requests", "Community", "/studio?view=requests", app.SectionLink("Request an app", "/studio?view=requests")))
	}
	return b.String() + "</div>"
}
