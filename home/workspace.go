package home

import (
	"context"
	"html"

	"sort"
	"strconv"
	"strings"

	"mu/inbox"
	"mu/internal/app"
	"mu/internal/service"
	"mu/service/apps"
	"mu/service/events"
)

// workspace shows apps kept on Home before the usual owned app tiles.
func workspace(owner, prompt string) string {
	var saved apps.CollectionResponse
	err := (apps.Server{}).Collection(service.WithAccount(context.Background(), owner), &apps.CollectionRequest{}, &saved)
	sort.Slice(saved.Items, func(i, j int) bool {
		return strings.ToLower(saved.Items[i].Name) < strings.ToLower(saved.Items[j].Name)
	})
	var b, tiles strings.Builder

	shortcuts, shortcutErr := apps.HomeShortcuts(owner)
	sort.SliceStable(shortcuts, func(i, j int) bool {
		return strings.ToLower(shortcuts[i].Name) < strings.ToLower(shortcuts[j].Name)
	})
	if err != nil || shortcutErr != nil {
		b.WriteString(`<p>Some apps could not be loaded. Please refresh Home.</p>`)
	}
	b.WriteString(`<div class="launcher-grid">`)
	count := 0
	seen := make(map[string]bool)
	add := func(record *apps.App, shortcut bool) {
		if record == nil || record.Price > 0 || seen[record.Slug] {
			return
		}
		seen[record.Slug] = true
		marker := ""
		if shortcut {
			marker = ` data-home-saved-app`
		}
		slug := html.EscapeString(record.Slug)
		tile := `<a href="/apps/` + slug + `" class="launcher-tile" data-home-app="` + slug + `"` + marker + `><img src="/apps/` + slug + `/icon.svg?v=` + strconv.FormatInt(record.UpdatedAt.Unix(), 10) + `" width="48" height="48" alt=""><span>` + html.EscapeString(record.Name) + `</span></a>`
		tiles.WriteString(tile)
		if shortcut || count < 8 {
			b.WriteString(tile)
			count++
		}
	}
	for i := range shortcuts {
		add(&shortcuts[i], true)
	}
	for _, a := range saved.Items {
		add(apps.GetApp(a.Slug), false)
	}
	b.WriteString(`</div><p data-home-empty`)
	if count > 0 {
		b.WriteString(` hidden`)
	}
	if name, slug := apps.RecommendedHomeApp(); count == 0 && slug != "" {
		b.WriteString(` class="section-actions"><a class="btn" href="/apps/` + html.EscapeString(slug) + `">Open ` + html.EscapeString(name) + `</a><a href="/apps">Browse apps</a></p>`)
	} else {
		b.WriteString(`><a href="/apps">Browse apps</a> and add the ones you use to Home.</p>`)
	}

	b.WriteString(`<template data-home-app-tiles>` + tiles.String() + `</template>`)
	appsCard := app.SectionCard("home-apps", "Apps", "/apps", b.String())
	recentCard := app.SectionCard("home-recent", "Recent", "", `<div data-home-recent class="recent-list"></div><p data-home-no-recent class="text-muted">Recently opened apps, services and conversations appear here.</p>`)
	return `<div data-home-workspace data-owner="` + html.EscapeString(owner) + `" class="home-launcher"><section aria-label="Ask Micro" data-home-prompt><div data-home-prompt-slot>` + prompt + `</div></section><div data-home-library><div class="home-launcher-main">` + appsCard + recentCard + `</div>` + homeWidgets(owner) + `</div></div>`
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
