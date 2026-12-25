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

// workspace shows the account's app shortcuts, including starter apps before
// the first customisation. Recent is an independent history.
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
		b.WriteString(`<p data-home-empty class="text-muted">Pin apps from Explore to keep them here.</p>`)
	}
	b.WriteString(`<template data-home-app-tiles>` + tiles.String() + `</template>`)
	appsCard := app.PreviewCard("home-apps", "Apps", "/apps", b.String())
	recentCard := app.SectionCard("home-recent", "Recent", "/home?view=activity", `<div data-home-recent class="recent-list"></div><p data-home-no-recent class="text-muted">Recently opened apps, services and conversations appear here.</p>`)
	return `<style>
@media(min-width:761px){
 .home-launcher [data-home-library]>.service-shortcuts{grid-column:1/-1;display:grid;grid-auto-flow:column;grid-auto-columns:minmax(76px,1fr);overflow-x:auto;width:100%}
 .home-launcher [data-home-library]>.service-shortcuts>a{min-width:0;padding-inline:2px}
}
/* Home owns the conversation layout; keep these styles out of the shared
   stylesheet imported by the standalone web client. */
.signed-in:has(.home-launcher) main{width:calc(100% - 2*var(--page-gutter));max-width:none}
.home-launcher [data-home-prompt],.home-launcher [data-home-prompt] .assistant-workspace,.home-launcher [data-home-prompt] .conversation{width:100%;max-width:none;min-width:0;margin-inline:0}
.home-launcher [data-home-prompt] #responses{max-height:50dvh;overflow:auto;background:transparent;box-shadow:none;border:0;border-radius:0;padding:0}
.home-launcher [data-home-prompt] #responses:not(:empty){margin-bottom:12px}
.home-launcher [data-home-prompt] #responses>.turn:last-child{min-height:0}
</style><div data-home-workspace data-owner="` + html.EscapeString(owner) + `" class="home-launcher"><section aria-label="Micro conversation" data-home-prompt><div class="home-chat-heading">@Micro</div><div data-home-prompt-slot>` + prompt + `</div></section>` + `<div data-home-library><div class="home-launcher-main">` + appsCard + recentCard + `</div>` + homeWidgets(owner) + pinnedAppsForOwner(owner) + `</div></div>`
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
