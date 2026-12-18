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
		if record == nil || record.Price > 0 || record.Cents > 0 || seen[record.Slug] || !shortcut && apps.IsDirectoryDuplicate(record.Slug) {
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
		if shortcut || count < 10 {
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
	if count == 0 && err == nil && shortcutErr == nil {
		// Prefer curated apps, then fall back to the local public directory.
		public := apps.Public()
		for _, curated := range []bool{true, false} {
			for _, record := range public {
				if count >= 4 {
					break
				}
				if record.Placed("home") == curated && !record.Unlisted {
					add(record, false)
				}
			}
		}
	}

	b.WriteString(`</div><p data-home-empty`)
	if count > 0 {
		b.WriteString(` hidden`)
	}
	b.WriteString(`><a href="/apps">Browse apps</a> and pin the ones you use to Home, or <a href="/apps/-/catalog">find apps to install</a>.</p>`)

	b.WriteString(`<template data-home-app-tiles>` + tiles.String() + `</template>`)
	appsCard := app.PreviewCard("home-apps", "Apps", "/apps", b.String())
	appsCard = strings.Replace(appsCard, `</h4></div>`, `</h4><a class="section-more" href="/studio?view=new-app">Create</a></div>`, 1)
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
