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
	var b, tiles strings.Builder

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
			tile := `<a href="/apps/` + html.EscapeString(a.Slug) + `" class="launcher-tile" data-home-app="` + html.EscapeString(a.Slug) + `"><img src="/apps/` + html.EscapeString(a.Slug) + `/icon.svg?v=` + strconv.FormatInt(record.UpdatedAt.Unix(), 10) + `" width="48" height="48" alt=""><span>` + html.EscapeString(a.Name) + `</span></a>`
			tiles.WriteString(tile)
			if count < 8 {
				b.WriteString(tile)
				count++
			}
		}
		b.WriteString(`</div><p data-home-empty`)
		if count > 0 {
			b.WriteString(` hidden`)
		}
		b.WriteString(`>No apps on Home yet. <a href="/apps">Browse apps</a> to get started.</p>`)
	}
	b.WriteString(`<template data-home-app-tiles>` + tiles.String() + `</template>`)
	appsCard := app.SectionCard("home-apps", "Apps", "/apps", b.String())
	recentCard := app.SectionCard("home-recent", "Recent", "", `<div data-home-recent class="recent-list"></div><p data-home-no-recent class="text-muted">Recently opened apps, services and conversations appear here.</p>`)
	ask := `<section aria-label="Ask Micro" data-home-prompt><div data-home-prompt-slot>` + prompt + `</div></section>`
	return `<div data-home-workspace data-owner="` + html.EscapeString(owner) + `" class="home-launcher"><div data-home-library><div class="home-launcher-main">` + appsCard + ask + recentCard + `</div>` + homeWidgets(owner) + `</div></div>`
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
