package home

import (
	"fmt"
	"html"
	"mu/service/apps"
	"net/url"
	"sort"
	"strings"
)

// The caller supplies approved catalogue entries in creation order.
func featuredApps(items []apps.Listing) string {
	if len(items) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(`<style>
.mu-strip{display:flex;gap:12px;overflow-x:auto;scroll-snap-type:x proximity;padding:3px 2px 10px;scrollbar-width:thin;min-width:0;max-width:100%}
.mu-strip>a{scroll-snap-align:start;text-decoration:none;box-sizing:border-box}
.mu-strip>a:focus-visible{outline:3px solid #8574ef;outline-offset:-3px}
.mu-feature{position:relative;isolation:isolate;overflow:hidden;display:flex;flex-direction:column;justify-content:center;align-items:start;flex:0 0 87%;min-height:238px;border-radius:20px;padding:clamp(18px,4vw,40px);background:linear-gradient(115deg,#161c33 20%,#403e87);color:white!important}
.mu-feature:only-child{flex-basis:100%}
.mu-feature:nth-child(2){background:linear-gradient(110deg,#092b32,#127966)}
.mu-feature:nth-child(3){background:linear-gradient(110deg,#2d162e,#9b4058)}
.mu-feature svg{position:absolute;right:0;top:0;height:100%;width:49%;z-index:-1}
.mu-feature img{position:absolute;width:16%;max-width:120px;right:14%;top:50%;transform:translateY(-50%) rotate(8deg);filter:drop-shadow(0 14px 16px #0005)}
.mu-feature strong{font-size:clamp(26px,4vw,42px);line-height:1.12;letter-spacing:-.04em;margin:8px 0}
.mu-feature strong,.mu-feature span{max-width:55%;overflow-wrap:anywhere;display:-webkit-box;-webkit-line-clamp:3;-webkit-box-orient:vertical;overflow:hidden}
.mu-feature small{letter-spacing:.14em;text-transform:uppercase;font-size:11px;font-weight:bold}
.mu-feature em{font:600 14px system-ui;background:white;color:#151827;border-radius:24px;padding:9px 16px;margin-top:16px}
.mu-shelf{margin:16px 0;min-width:0}
.mu-shelf h2{font-size:16px;margin:0 0 5px}
.mu-shelf .mu-strip{padding-bottom:4px}
.mu-tile{flex:0 0 164px;display:grid;grid-template-columns:28px minmax(0,1fr);column-gap:9px;align-content:center;min-height:48px;color:inherit;font-size:14px;line-height:1.35;overflow-wrap:anywhere}
.mu-tile img{grid-row:1/3;align-self:center;width:28px;height:28px;object-fit:contain;border-radius:6px}
.mu-tile strong{font-weight:600;display:-webkit-box;-webkit-line-clamp:2;-webkit-box-orient:vertical;overflow:hidden}
.mu-tile small{font-size:12px;opacity:.78}
@media(max-width:520px){.mu-feature{flex-basis:94%;min-height:212px}.mu-feature span{font-size:14px}.mu-feature img{width:21%;right:10%}.mu-tile{flex-basis:142px}}
</style><div class="mu-strip" role="region" aria-label="New apps" tabindex="0">`)
	for i, v := range items[:min(3, len(items))] {
		fmt.Fprintf(&b, `<a class="mu-feature" href="/apps/%s"><small>New apps · %02d</small><strong>%s</strong><span>%s</span><em>Open · %s</em>`, html.EscapeString(url.PathEscape(v.OpenSlug)), i+1, html.EscapeString(v.Name), html.EscapeString(v.Description), html.EscapeString(v.Price))
		b.WriteString(`<svg aria-hidden="true" viewBox="0 0 360 260" preserveAspectRatio="xMidYMid slice" fill="none" stroke="white">`)
		for j := 0; j < 21; j++ {
			switch i {
			case 0:
				fmt.Fprintf(&b, `<ellipse cx="203" cy="130" rx="%d" ry="109" transform="rotate(%d 203 130)" opacity=".24"/>`, 42+j*6, j*8)
			case 1:
				fmt.Fprintf(&b, `<path d="M0 %d Q112 %d 180 130 T380 %d" opacity=".23"/>`, 260-j*9, 48-j*6, 24+j*12)
			case 2:
				fmt.Fprintf(&b, `<rect x="%d" y="%d" width="%d" height="%d" rx="24" transform="rotate(%d 202 130)" opacity=".24"/>`, 154-j*5, 82-j*5, 96+j*10, 96+j*10, j*4)
			}
		}
		b.WriteString("</svg>" + shelfIcon(v) + "</a>")
	}
	return b.String() + "</div>"
}

func shelfIcon(v apps.Listing) string {
	return fmt.Sprintf(`<img loading="lazy" alt="" src="/apps/%s/icon.svg?v=%d">`, html.EscapeString(url.PathEscape(v.Slug)), v.Updated)
}

func appShelves(items []apps.Listing) string {
	var b strings.Builder
	row := func(label string, list []apps.Listing) {
		if len(list) < 2 {
			return
		}
		fmt.Fprintf(&b, `<section class="mu-shelf"><h2>%s</h2><div class="mu-strip" tabindex="0">`, label)
		for _, v := range list[:min(len(list), 10)] {
			fmt.Fprintf(&b, `<a class="mu-tile" href="/apps/%s">%s<strong>%s</strong><small>%s</small></a>`, html.EscapeString(url.PathEscape(v.OpenSlug)), shelfIcon(v), html.EscapeString(v.Name), html.EscapeString(v.Price))
		}
		b.WriteString("</div></section>")
	}
	var popular []apps.Listing
	for _, v := range items {
		if v.Launches > 0 {
			popular = append(popular, v)
		}
	}
	sort.SliceStable(popular, func(i, j int) bool { return popular[i].Launches > popular[j].Launches })
	row("Popular", popular)
	for _, group := range []struct{ name, tags string }{
		{"Watch, read and listen", "video audio news reading podcasts radio"},
		{"Community", "social local groups community"},
		{"Games", "games game puzzle arcade"},
		{"Learning", "learning education kids"},
		{"Productivity", "productivity tools utilities"},
	} {
		var list []apps.Listing
		for _, v := range items {
			for _, tag := range strings.Split(strings.ToLower(v.Tags), ",") {
				tag = strings.TrimSpace(tag)
				if tag != "" && strings.Contains(" "+group.tags+" ", " "+tag+" ") {
					list = append(list, v)
					break
				}
			}
		}
		row(group.name, list)
	}
	if b.Len() > 0 {
		b.WriteString("<h2>All apps</h2>")
	}
	return b.String()
}
