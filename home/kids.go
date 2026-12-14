package home

import (
	"fmt"
	"html"
	"net/url"
	"strconv"
	"strings"

	"mu/internal/app"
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
	if signedIn {
		recent := app.SectionCard("kids-recent", "Continue playing", "", `<div class="launcher-grid"></div>`)
		recent = strings.Replace(recent, `id="kids-recent"`, `id="kids-recent" data-kids-recent hidden`, 1)
		catalogue := app.SectionCard("kids-apps", "Kids apps", "/apps?category=kids&pricing=free", kidsTiles(learning.String(), explore.String()))
		catalogue = strings.Replace(catalogue, `id="kids-apps"`, `id="kids-apps" data-kids-catalogue`, 1)
		return `<div class="home-launcher" data-kids-home>
<style>
[data-kids-home] .home-widgets .launcher-grid{grid-template-columns:repeat(auto-fit,minmax(64px,1fr));gap:6px}
[data-kids-home] .home-widgets h3{font-size:.95rem;margin:0 0 4px}
[data-kids-home] .launcher-grid+h3{margin-top:12px}
[data-kids-home] .home-widgets .launcher-tile{padding:4px 0;font-size:.85rem}
[data-kids-home] .home-widgets .launcher-tile img{width:34px;height:34px}
[data-kids-home] .home-launcher-main:empty{display:none}
[data-kids-home] .home-launcher-main:empty+.home-widgets{grid-column:1/-1}
</style>
<div class="text-muted">Play and learn. Pick an activity to get started.</div>
<div data-home-library><div class="home-launcher-main">` + kidsPlayer(featured, true) + `</div>
<div class="home-widgets">` + recent + catalogue + `</div></div></div>`
	}
	var b strings.Builder
	b.WriteString(`<section class="guest-welcome" aria-labelledby="guest-kids-title">
<h1 id="guest-kids-title">Play and learn.</h1>
<p>Read a story, practise maths or solve a puzzle together. Pick a free activity to get started.</p>
</section>
`)
	b.WriteString(`<div class="guest-kids-grid">` + kidsPlayer(featured, false) + `<section class="launcher-section guest-apps" data-kids-catalogue aria-labelledby="guest-apps-title">
<div class="guest-apps-heading"><h2 id="guest-apps-title">Kids apps</h2><a href="/apps?category=kids&amp;pricing=free">See all Kids apps</a></div>`)
	return b.String() + kidsTiles(learning.String(), explore.String()) + `</section></div>`
}

func kidsTiles(learning, explore string) string {
	var b strings.Builder
	if len(learning)+len(explore) == 0 {
		b.WriteString(`<p class="text-muted">No Kids apps are available yet.</p>`)
	}
	if learning != "" {
		b.WriteString(`<h3>Learning</h3><div class="launcher-grid">` + learning + `</div>`)
	}
	if explore != "" {
		b.WriteString(`<h3>Explore</h3><div class="launcher-grid">` + explore + `</div>`)
	}
	return b.String()
}

// The authenticated widget provides the storage bridge. Anonymous embeds
// keep the raw document's sandbox and never receive an account bridge.
func kidsPlayer(record *apps.App, signedIn bool) string {
	if record == nil {
		return ""
	}
	name := html.EscapeString(record.Name)
	path := "/apps/" + html.EscapeString(url.PathEscape(record.Slug))
	card, heading := "launcher-section guest-kids-activity", "guest-apps-heading"
	frame := apps.EmbedHTML("", record.Slug, record.Name)
	if signedIn {
		card, heading = "section-card", "section-card-head"
		frame = `<iframe class="embedded-app" loading="lazy" title="` + name + `" src="` + path + `?widget=1"></iframe>`
	}
	return `<section class="` + card + `" data-kids-player aria-label="Activity player">
<style>
[data-kids-player]{min-width:0}
.guest-kids-grid [data-kids-player]:not([data-expanded]){align-self:start}
[data-kids-player] .embedded-app{border:0}
[data-kids-player] .section-card-head{flex-wrap:wrap;align-items:center;gap:8px}
[data-kids-player] .section-card-head h2{margin-right:auto}
[data-kids-player].section-card:not([data-expanded]) .embedded-app{display:block;width:100%;height:clamp(360px,65dvh,800px)}
[data-kids-player][data-expanded] .section-card-head{margin:0}
html:has([data-kids-player][data-expanded]),body:has([data-kids-player][data-expanded]){overflow:hidden}
section[data-kids-player][data-expanded]{position:fixed;inset:0;z-index:150;box-sizing:border-box;width:100%;max-width:none;height:100vh;height:100dvh;display:grid;grid-template-rows:auto minmax(0,1fr);row-gap:12px;margin:0;border-radius:0;padding:max(12px,env(safe-area-inset-top)) 12px max(12px,env(safe-area-inset-bottom))}
[data-kids-player][data-expanded] .embedded-app{width:100%;height:100%;min-height:0;max-height:none;max-width:none;margin:0}
[data-kids-catalogue] a[aria-current="true"]{outline:2px solid currentColor;border-radius:8px}
</style>
<div class="` + heading + `"><h2 aria-live="polite">` + name + `</h2>
<button type="button" data-expand-player hidden aria-pressed="false">Expand</button>
<a href="` + path + `">Open full app</a></div>` + frame + `</section>`
}
