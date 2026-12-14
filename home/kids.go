package home

import (
	"fmt"
	"html"
	"net/url"
	"strconv"
	"strings"

	"mu/internal/auth"
	"mu/service/apps"
)

// PublicTiles limits the guest launcher to free catalogue apps.
func PublicTiles(public []*apps.App) string {
	var tiles strings.Builder
	shown := 0
	for _, record := range public {
		if !catalogueApp(record) {
			continue
		}
		writeTile(&tiles, record)
		shown++
		if shown == 20 {
			break
		}
	}
	if shown == 0 {
		return `<p class="text-muted">No public apps are available yet.</p>`
	}
	return `<div class="launcher-grid">` + tiles.String() + `</div>`
}

func catalogueApp(record *apps.App) bool {
	return record.Public && record.Price == 0 && (record.AuthorID == auth.OperatorID || record.AuthorID == "asim")
}

func writeTile(tiles *strings.Builder, record *apps.App) {
	slug := html.EscapeString(url.PathEscape(record.Slug))
	fmt.Fprintf(tiles, `<a href="/apps/%s" class="launcher-tile"><img src="/apps/%s/icon.svg?v=%s" alt="" width="44" height="44" loading="lazy"><span>%s</span></a>`,
		slug, slug, strconv.FormatInt(record.UpdatedAt.Unix(), 10), html.EscapeString(record.Name))
}

// KidsHTML shares the public activities with signed-in Home. Only the
// signed-in page has a slot for account-scoped device history.
func KidsHTML(public []*apps.App, signedIn bool) string {
	var learning, explore strings.Builder
	var featured *apps.App
	for _, record := range public {
		if !catalogueApp(record) || !record.IsKids() {
			continue
		}
		if featured == nil || record.Slug == "pattern-play" {
			featured = record
		}
		switch strings.SplitN(record.Slug, "-", 2)[0] {
		case "maths", "math", "reading", "writing", "spelling", "phonics", "literacy", "learning":
			writeTile(&learning, record)
		default:
			writeTile(&explore, record)
		}
	}
	var b strings.Builder
	b.WriteString(`<section class="guest-welcome" aria-labelledby="guest-kids-title">
<h1 id="guest-kids-title">Play and learn.</h1>
<p>Read a story, practise maths or solve a puzzle together. Pick a free activity to get started.</p>
</section>
`)
	if signedIn {
		b.WriteString(`<section class="launcher-section" data-kids-recent hidden><h2>Continue playing</h2><div class="launcher-grid"></div></section>`)
	}
	b.WriteString(`<div class="guest-kids-grid">` + kidsPlayer(featured, signedIn) + `<section class="launcher-section guest-apps" data-kids-catalogue aria-labelledby="guest-apps-title">
<div class="guest-apps-heading"><h2 id="guest-apps-title">Kids apps</h2><a href="/apps?category=kids&amp;pricing=free">See all Kids apps</a></div>`)
	if learning.Len()+explore.Len() == 0 {
		b.WriteString(`<p class="text-muted">No Kids apps are available yet.</p>`)
	}
	if learning.Len() > 0 {
		b.WriteString(`<h3>Learning</h3><div class="launcher-grid">` + learning.String() + `</div>`)
	}
	if explore.Len() > 0 {
		b.WriteString(`<h3>Explore</h3><div class="launcher-grid">` + explore.String() + `</div>`)
	}
	return b.String() + `</section></div>`
}

// The authenticated widget provides the storage bridge. Anonymous embeds
// keep the raw document's sandbox and never receive an account bridge.
func kidsPlayer(record *apps.App, signedIn bool) string {
	if record == nil {
		return ""
	}
	name := html.EscapeString(record.Name)
	path := "/apps/" + html.EscapeString(url.PathEscape(record.Slug))
	frame := apps.EmbedHTML("", record.Slug, record.Name)
	if signedIn {
		frame = `<iframe class="embedded-app" loading="lazy" title="` + name + `" src="` + path + `?widget=1"></iframe>`
	}
	return `<section class="launcher-section guest-kids-activity" data-kids-player aria-label="Activity player">
<style>
[data-kids-player]{min-width:0}
[data-kids-player]:not([data-expanded]){align-self:start}
[data-kids-player] .embedded-app{border:0}
[data-kids-player][data-expanded]{position:fixed;inset:0;z-index:150;box-sizing:border-box;height:100vh;height:100dvh;display:grid;grid-template-rows:auto minmax(0,1fr);row-gap:12px;margin:0;border-radius:0;padding:max(12px,env(safe-area-inset-top)) 12px max(12px,env(safe-area-inset-bottom))}
[data-kids-player][data-expanded] .embedded-app{height:100%;min-height:0;max-height:none;max-width:none;margin:0}
[data-kids-catalogue] a[aria-current="true"]{outline:2px solid currentColor;border-radius:8px}
</style>
<div class="guest-apps-heading"><h2 aria-live="polite">` + name + `</h2>
<button type="button" data-expand-player hidden aria-pressed="false">Expand</button>
<a href="` + path + `">Open full app</a></div>` + frame + `</section>`
}
