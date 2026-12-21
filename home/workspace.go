package home

import (
	"context"
	"html"
	"sort"
	"strconv"
	"strings"

	"mu/inbox"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/service"
	"mu/service/apps"
	"mu/service/events"
)

// workspace shows only explicit app pins; Recent is an independent history.
func workspace(owner, prompt string) string {
	var saved apps.CollectionResponse
	err := (apps.Server{}).Collection(service.WithAccount(context.Background(), owner), &apps.CollectionRequest{}, &saved)
	var b, tiles strings.Builder

	shortcuts, shortcutErr := apps.HomeShortcuts(owner)
	sort.SliceStable(shortcuts, func(i, j int) bool {
		return strings.ToLower(shortcuts[i].Name) < strings.ToLower(shortcuts[j].Name)
	})
	if err != nil || shortcutErr != nil {
		b.WriteString(`<p>Some apps could not be loaded. Please refresh Home.</p>`)
	}
	b.WriteString(`<div class="launcher-grid">`)
	seen := make(map[string]bool)
	add := func(record *apps.App, pinned bool) {
		if record == nil || record.Price > 0 || record.Cents > 0 || seen[record.Slug] {
			return
		}
		seen[record.Slug] = true
		marker := ""
		if pinned {
			marker = ` data-home-saved-app`
		}
		slug := html.EscapeString(record.Slug)
		tile := `<a href="/apps/` + slug + `" class="launcher-tile" data-home-app="` + slug + `"` + marker + `><img src="/apps/` + slug + `/icon.svg?v=` + strconv.FormatInt(record.UpdatedAt.Unix(), 10) + `" width="48" height="48" alt=""><span>` + html.EscapeString(record.Name) + `</span></a>`
		tiles.WriteString(tile)
		if pinned {
			b.WriteString(tile)
		}
	}
	for i := range shortcuts {
		add(&shortcuts[i], true)
	}
	// Keep account-owned metadata in the inert Recent template, not the grid.
	for _, a := range saved.Items {
		if record := apps.GetApp(a.Slug); record != nil && record.AuthorID == owner {
			add(record, false)
		}
	}
	b.WriteString(`</div>`)
	if len(shortcuts) == 0 && shortcutErr == nil {
		b.WriteString(`<p data-home-empty class="text-muted">Open an app and choose Pin to Home to keep it here.</p>`)
	}
	b.WriteString(`<template data-home-app-tiles>` + tiles.String() + `</template>`)
	appsCard := app.PreviewCard("home-apps", "Pinned apps", "/apps", b.String())
	recentCard := app.SectionCard("home-recent", "Recent", "", `<div data-home-recent class="recent-list"></div><p data-home-no-recent class="text-muted">Recently opened apps, services and conversations appear here.</p>`)
	recentCard = strings.Replace(recentCard, `id="home-recent"`, `id="home-recent" hidden`, 1)
	return `<div data-home-workspace data-owner="` + html.EscapeString(owner) + `" class="home-launcher"><section aria-label="Ask Micro" data-home-prompt><div data-home-prompt-slot>` + prompt + `</div></section>` + `<div data-home-library><div class="home-launcher-main">` + appsCard + recentCard + `</div>` + homeWidgets(owner) + pinnedAppsForOwner(owner) + `</div></div>`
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

// Service shortcuts are account preferences, not a second service directory.
func pinnedAppsForOwner(owner string) string {
	acc, err := auth.GetAccount(owner)
	if err != nil || acc == nil {
		return ""
	}
	return pinnedApps(acc)
}
