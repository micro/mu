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
	for _, record := range public {
		if !catalogueApp(record) || !record.IsKids() {
			continue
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
	b.WriteString(`<div class="guest-kids-grid">` + guestKidsActivity(public) + `<section class="launcher-section guest-apps" data-kids-catalogue aria-labelledby="guest-apps-title">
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

// Only feature the catalogue publisher's known activities in the Kids page.
func guestKidsActivity(public []*apps.App) string {
	var game, story *apps.App
	for _, record := range public {
		if !catalogueApp(record) || !record.IsKids() {
			continue
		}
		switch record.Slug {
		case "pattern-play":
			game = record
		case "story-time-library":
			story = record
		}
	}
	if game == nil && story == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString(`<section class="launcher-section guest-kids-activity" aria-label="Featured activities">`)
	if game != nil {
		b.WriteString(`<div class="guest-apps-heading"><h2>Pattern Play</h2><a href="/apps/pattern-play">Open full app</a></div>` + apps.EmbedHTML("", game.Slug, game.Name))
	}
	if story != nil {
		b.WriteString(`<p><a href="/apps/story-time-library">Read or watch a story</a></p>`)
	}
	b.WriteString(`</section>`)
	return b.String()
}
