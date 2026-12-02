package home

import (
	"context"
	"html"

	"mu/service/events"
	"sort"
	"strconv"
	"strings"

	"mu/inbox"
	"mu/internal/app"
	"mu/internal/service"
	"mu/service/apps"
)

// workspace offers owned apps as links alongside the assistant prompt.
func workspace(owner, prompt string) string {
	var saved apps.CollectionResponse
	err := (apps.Server{}).Collection(service.WithAccount(context.Background(), owner), &apps.CollectionRequest{}, &saved)
	sort.Slice(saved.Items, func(i, j int) bool {
		return strings.ToLower(saved.Items[i].Name) < strings.ToLower(saved.Items[j].Name)
	})
	var b strings.Builder
	b.WriteString(`<div data-home-workspace data-owner="` + html.EscapeString(owner) + `" class="home-launcher"><div data-home-library><section class="launcher-section" aria-label="Ask Micro" data-home-prompt><h2 class="sr-only">Ask Micro</h2><div data-home-prompt-slot><div>` + prompt + `</div></div></section>` + homeWidgets(owner) + `<section class="launcher-section" aria-label="Recent" data-home-resume><div class="home-launcher-heading"><h2>Recent</h2><button type="button" class="btn-quiet" data-recent-clear>Clear recent</button></div><div data-home-recent class="launcher-grid"></div><p data-home-no-recent class="text-muted">Apps, services, agents and threads you open will appear here.</p></section><section class="launcher-section" aria-label="Apps" data-home-apps><div class="home-launcher-heading"><h2>Apps</h2><div class="form-actions"><a href="/apps">All apps</a><a href="/apps/new">Create app</a></div></div><div class="form-actions" role="group" aria-label="App categories"><button type="button" data-home-category="all" aria-pressed="true">All</button><button type="button" data-home-category="kids" aria-pressed="false">Kids</button></div>`)

	if err != nil {
		b.WriteString(`<p>Your apps could not be loaded. Please refresh Home.</p>`)
	} else {
		b.WriteString(`<div class="launcher-grid">`)
		count := 0
		for _, a := range saved.Items {
			record := apps.GetApp(a.Slug)
			if record == nil || record.Price > 0 {
				continue
			}
			category := "other"
			for _, tag := range strings.Split(record.Tags, ",") {
				if strings.EqualFold(strings.TrimSpace(tag), "kids") {
					category = "kids"
				}
			}
			count++
			b.WriteString(`<a href="/apps/` + html.EscapeString(a.Slug) + `" class="launcher-tile" data-home-app="` + html.EscapeString(a.Slug) + `" data-category="` + category + `"><img src="/apps/` + html.EscapeString(a.Slug) + `/icon.svg?v=` + strconv.FormatInt(record.UpdatedAt.Unix(), 10) + `" width="48" height="48" alt=""><span>` + html.EscapeString(a.Name) + `</span></a>`)
		}
		b.WriteString(`</div><p data-home-empty`)
		if count > 0 {
			b.WriteString(` hidden`)
		}
		b.WriteString(`>No apps here yet. Browse apps or Ask Micro to build something for you.</p>`)
	}
	b.WriteString(`</section></div></div>`)
	return b.String()
}

// Home previews read local messages and cached calendar data only.
func homeWidgets(owner string) string {
	messages := inbox.Preview(owner)
	if messages == "" {
		messages = `<p class="text-muted">No new messages.</p>`
	}
	refresh := "false"
	if !events.OverviewFresh(owner) {
		refresh = "true"
	}
	return `<div class="home-widgets" data-home-widgets data-refresh="` + refresh + `">` + events.Preview(owner, events.CachedOverview(owner)) + app.PreviewCard("home-inbox-preview", "Inbox", "/inbox", messages) + `</div>`
}
