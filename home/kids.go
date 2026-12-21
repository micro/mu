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

// PublicTiles is a compact launcher for a small set of free, curated apps.
// Match known useful activities rather than filling the grid with arbitrary
// community uploads or suggesting account-only services to a guest.
func PublicTiles(public []*apps.App) string {
	var tiles strings.Builder
	seen := map[string]bool{}
	count := 0
	// Lead with substantial, independently useful activities from XYZ.
	// The older choices remain fallbacks for installations with a smaller catalogue.
	for _, choice := range []struct{ slug, name string }{
		{"whiteboard", "Whiteboard"},
		{"pdf-editor", "PDF Editor"},
		{"kanban", "Kanban"},
		{"meal-planner", "Meal Planner"},
		{"shopping-list", "Shopping List"},
		{"focus-timer", "Focus Timer"},
		{"image-resizer", "Image Resizer"},
		{"world-explorer", "World Explorer"},
		{"arabic-basics", "Arabic Basics"},
		{"unit-converter", "Unit Converter"},
		{"reading-practice", "Reading Practice"},
		{"story-time", "Story Time"},
		{"number-bonds", "Number Bonds"},
		{"calculator", "Calculator"},
	} {
		var selected *apps.App
		for _, record := range public {
			if !catalogueApp(record) || record.Unlisted || !strings.EqualFold(record.Name, choice.name) || seen[record.Slug] {
				continue
			}
			// Prefer the canonical copy to an older app with the same name.
			if selected == nil || record.Slug == "xyz-"+choice.slug {
				selected = record
			}
			if record.Slug == choice.slug {
				selected = record
				break
			}
		}
		if selected == nil {
			continue
		}
		writeTile(&tiles, selected)
		seen[selected.Slug] = true
		count++
		if count == 8 {
			break
		}
	}
	if tiles.Len() == 0 {
		return `<p class="text-muted">Explore available public apps.</p>`
	}
	return `<div class="launcher-grid">` + tiles.String() + `</div>`
}

func catalogueApp(record *apps.App) bool {
	return record != nil && record.Public && record.Price == 0 && record.Cents == 0 && (record.AuthorID == auth.OperatorID || record.AuthorID == "asim")
}

func writeTile(tiles *strings.Builder, record *apps.App) {
	tiles.WriteString(launcherTile(record, ""))
}

// launcherTile keeps public, Kids and personal launcher icons and labels
// identical. attrs contains only trusted, escaped account-scoped markers.
func launcherTile(record *apps.App, attrs string) string {
	slug := html.EscapeString(url.PathEscape(record.Slug))
	return fmt.Sprintf(`<a href="/apps/%s" class="launcher-tile"%s><img src="/apps/%s/icon.svg?v=%s" alt="" width="44" height="44" loading="lazy"><span>%s</span></a>`,
		slug, attrs, slug, strconv.FormatInt(record.UpdatedAt.Unix(), 10), html.EscapeString(record.Name))
}

// Older installs and XYZ copies can have the same display name under
// different slugs. Prefer the matching URL without changing stored apps.
func kidsCatalogue(public []*apps.App, signedIn bool) []*apps.App {
	var tiles []*apps.App
	positions := make(map[string]int)
	for _, a := range public {
		if !catalogueApp(a) || !a.IsKids() {
			continue
		}
		name := strings.ToLower(strings.Join(strings.Fields(a.Name), " "))
		if !signedIn && name != "" {
			if i, found := positions[name]; found {
				if a.Slug == strings.ReplaceAll(name, " ", "-") {
					tiles[i] = a
				}
				continue
			}
			positions[name] = len(tiles)
		}
		tiles = append(tiles, a)
	}
	return tiles
}

// KidsHTML shares the public activities with signed-in Home. Only the
// signed-in page has a slot for account-scoped device history.
func KidsHTML(public []*apps.App, signedIn bool) string {
	var learning, explore strings.Builder
	var featured *apps.App
	for _, record := range kidsCatalogue(public, signedIn) {
		if featured == nil || record.Placed("kids-feature") {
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
		catalogue := app.SectionCard("kids-apps", "Kids apps", "/apps?category=kids&pricing=free", kidsTiles(learning.String(), explore.String(), signedIn))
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
	return b.String() + kidsTiles(learning.String(), explore.String(), signedIn) + `</section></div>`
}

func kidsTiles(learning, explore string, grouped bool) string {
	if len(learning)+len(explore) == 0 {
		return `<p class="text-muted">No Kids apps are available yet.</p>`
	}
	if !grouped {
		return `<div class="launcher-grid">` + learning + explore + `</div>`
	}
	var b strings.Builder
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
.guest-kids-grid [data-kids-player]{align-self:start}
.guest-kids-grid .guest-apps .launcher-tile:nth-child(n+10){display:flex}
[data-kids-player] .embedded-app{border:0}
[data-kids-player] .section-card-head{flex-wrap:wrap;align-items:center;gap:8px}
[data-kids-player] .section-card-head h2{margin-right:auto}
[data-kids-player].section-card .embedded-app{display:block;width:100%;height:clamp(360px,65dvh,800px)}
[data-kids-catalogue] a[aria-current="true"]{outline:2px solid currentColor;border-radius:8px}
</style>
<div class="` + heading + `"><h2 aria-live="polite">` + name + `</h2>
<a href="` + path + `">Open App</a></div>` + frame + `</section>`
}
