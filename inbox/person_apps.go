package inbox

import (
	"fmt"
	"html"
	"sort"
	"strings"

	"mu/internal/auth"
	"mu/internal/flag"
	"mu/service/apps"
)

func personApps(owner, viewer string) string {
	if owner != viewer && auth.IsBanned(owner) {
		return ""
	}
	list := apps.OwnedBy(owner)
	visible := make([]*apps.App, 0, len(list))
	for _, a := range list {
		if !profileAppVisible(a, owner == viewer) {
			continue
		}
		visible = append(visible, a)
	}
	if owner == viewer {
		sort.SliceStable(visible, func(i, j int) bool {
			return visible[i].Public && !visible[i].Unlisted && (!visible[j].Public || visible[j].Unlisted)
		})
	}
	return profileApps(visible, owner == viewer)
}

func profileApps(list []*apps.App, own bool) string {
	if len(list) == 0 && !own {
		return ""
	}
	var b strings.Builder
	b.WriteString(`<section class="section-card section-stack"><div class="section-card-head"><h2>Apps</h2>`)
	if own {
		b.WriteString(`<a class="section-more" href="/apps">Manage apps</a>`)
	}
	b.WriteString(`</div>`)
	if len(list) == 0 {
		b.WriteString(`<p class="text-muted">You haven't created any apps yet. <a href="/studio">Build your first app in Studio</a>.</p>`)
	}
	b.WriteString(`<div class="launcher-grid">`)
	for _, a := range list {
		path := "/apps/" + a.Slug
		b.WriteString(`<a class="launcher-tile" href="` + html.EscapeString(path) + `"><img width="44" height="44" src="` + html.EscapeString(fmt.Sprintf("%s/icon.svg?v=%d", path, a.UpdatedAt.Unix())) + `" alt=""><span>` + html.EscapeString(a.Name) + `</span>`)
		if own && (!a.Public || a.Unlisted) {
			label := "Private"
			if a.Unlisted {
				label = "Unlisted"
			}
			b.WriteString(`<small class="text-muted">` + label + `</small>`)
		}
		b.WriteString(`</a>`)
	}
	b.WriteString(`</div></section>`)
	return b.String()
}

func profileAppVisible(a *apps.App, own bool) bool {
	return own || (a.Public && !a.Unlisted && !flag.IsHidden("app", a.Slug))
}
