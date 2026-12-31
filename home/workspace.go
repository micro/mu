package home

import (
	"context"
	"html"
	"sort"
	"strings"

	"mu/inbox"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/service"
	"mu/service/apps"
	"mu/service/events"
)

func launcher(owner string) string {
	var saved apps.CollectionResponse
	err := (apps.Server{}).Collection(service.WithAccount(context.Background(), owner), &apps.CollectionRequest{}, &saved)
	var b, tiles strings.Builder

	shortcuts, shortcutErr := launcherShortcuts(owner)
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
		tile := launcherTile(record, ` data-home-app="`+slug+`"`+marker)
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
		b.WriteString(`<p data-home-empty class="text-muted"><a href="/apps">Explore apps</a> and pin your favourites here.</p>`)
	}
	b.WriteString(`<template data-home-app-tiles>` + tiles.String() + `</template>`)
	return b.String()
}

func personalApps(owner string) string {
	shortcuts := app.SectionCard("home-apps", "Shortcuts", "", launcher(owner))
	recent := app.SectionCard("home-recent", "Recently opened", "", `<div data-home-recent data-apps-only class="recent-list"></div><p data-home-no-recent class="text-muted">Apps you open on this device will appear here.</p>`)
	actions := `<div class="form-actions">` + app.ActionLink("/apps", "Explore apps") + app.TextLink("My apps", "/apps?view=mine") + `</div>`
	return `<div class="home-launcher"><div data-home-library><div class="home-launcher-main">` + shortcuts + actions + `</div><div class="home-widgets">` + recent + `</div></div></div>`
}

func workspace(owner, prompt string) string {
	appsCard := app.PreviewCard("home-apps", "Apps", "/home?view=apps", launcher(owner))
	recentCard := app.SectionCard("home-recent", "Recent", "/home?view=activity", `<div data-home-recent class="recent-list"></div><p data-home-no-recent class="text-muted">Recently opened apps, services and conversations appear here.</p>`)
	return `<div data-home-workspace data-owner="` + html.EscapeString(owner) + `" class="home-launcher"><div data-home-library><div class="home-launcher-main"><section class="section-card" aria-label="Micro conversation" data-home-prompt><div data-home-prompt-slot>` + prompt + `</div></section>` + appsCard + pinnedServicesForOwner(owner) + `</div><div class="home-side">` + recentCard + homeWidgets(owner) + `</div></div></div>`
}

// Home previews read local messages and cached calendar data only.
func homeWidgets(owner string) string {
	messages := inbox.Preview(owner)
	if messages == "" {
		messages = `<p data-home-empty class="text-muted">No new messages.</p>`
	}
	refresh := "false"
	if !events.OverviewFresh(owner) {
		refresh = "true"
	}
	return `<div class="home-widgets" data-home-widgets data-refresh="` + refresh + `">` + events.Preview(owner, events.CachedOverview(owner)) + app.PreviewCard("home-inbox-preview", "Inbox", "/inbox", messages) + `</div>`
}

// Service shortcuts are account preferences, not a second service directory.
func pinnedServicesForOwner(owner string) string {
	acc, err := auth.GetAccount(owner)
	if err != nil || acc == nil {
		return ""
	}
	return pinnedServices(acc)
}

func launcherShortcuts(owner string) ([]apps.App, error) {
	rows, err := apps.HomeShortcuts(owner)
	if err != nil {
		return nil, err
	}
	sort.SliceStable(rows, func(i, j int) bool {
		return strings.ToLower(rows[i].Name) < strings.ToLower(rows[j].Name)
	})
	out := rows[:0]
	seen := map[string]bool{}
	for _, v := range rows {
		if v.Price > 0 || v.Cents > 0 || seen[v.Slug] {
			continue
		}
		seen[v.Slug] = true
		out = append(out, v)
	}
	return out, nil
}
