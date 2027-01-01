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
	// Honour managed Studio placements first. Fill gaps by usage,
	// keeping creation order for ties and leaving the directory intact.
	picks := append([]apps.Listing(nil), items...)
	sort.SliceStable(picks, func(i, j int) bool {
		if picks[i].Featured != picks[j].Featured {
			return picks[i].Featured
		}
		if picks[i].Featured {
			return false
		}
		return picks[i].Launches > picks[j].Launches
	})
	var b strings.Builder
	b.WriteString(`<style>
.mu-picks{display:grid;grid-template-columns:minmax(0,2fr) minmax(0,1fr);gap:12px}
.mu-picks + .app-directory-form{margin-block-start:var(--section-gap,20px)}
.mu-picks .mu-feature{grid-row:span 2}
.mu-picks a:only-child{grid-column:1/-1}
.mu-pick{display:flex;align-items:center;gap:12px;padding:16px;background:#103e3e;border-radius:16px;color:white!important;text-decoration:none;overflow-wrap:anywhere}
.mu-pick:nth-child(3){background:#54243e}
.mu-pick:last-child:nth-child(2){grid-row:span 2}
.mu-pick img{width:clamp(32px,4vw,54px);height:auto}
.mu-pick small{display:block;margin-top:4px}
@media(max-width:720px){
.mu-picks{grid-template-columns:repeat(2,minmax(0,1fr));gap:8px}
.mu-picks .mu-feature,.mu-pick:last-child:nth-child(2){grid-column:1/-1;grid-row:auto}
.mu-pick{padding:12px;gap:8px;flex-wrap:wrap;font-size:14px}
}
.mu-picks a:focus-visible{outline:3px solid #8574ef;outline-offset:-3px}
.mu-feature{position:relative;isolation:isolate;overflow:hidden;display:flex;flex-direction:column;justify-content:center;align-items:start;box-sizing:border-box;text-decoration:none;min-height:238px;border-radius:20px;padding:clamp(18px,4vw,40px);background:linear-gradient(115deg,#161c33 20%,#403e87);color:white!important}
.mu-feature svg{position:absolute;right:0;top:0;height:100%;width:49%;z-index:-1}
.mu-feature img{position:absolute;width:16%;max-width:120px;right:14%;top:50%;transform:translateY(-50%) rotate(8deg);filter:drop-shadow(0 14px 16px #0005)}
.mu-feature strong{font-size:clamp(26px,4vw,42px);line-height:1.12;letter-spacing:-.04em;margin:8px 0}
.mu-feature strong,.mu-feature span{max-width:55%;overflow-wrap:anywhere;display:-webkit-box;-webkit-line-clamp:3;-webkit-box-orient:vertical;overflow:hidden}
.mu-feature small{letter-spacing:.14em;text-transform:uppercase;font-size:11px;font-weight:bold}
.mu-feature em{font:600 14px system-ui;background:white;color:#151827;border-radius:24px;padding:9px 16px;margin-top:16px}
@media(max-width:520px){.mu-feature{min-height:190px}.mu-feature span{font-size:14px}.mu-feature img{width:21%;right:10%}}
</style><div class="mu-picks">`)
	v := picks[0]
	fmt.Fprintf(&b, `<a class="mu-feature" href="/apps/%s"><small>Featured</small><strong>%s</strong><span>%s</span><em>Open · %s</em>`, html.EscapeString(url.PathEscape(v.OpenSlug)), html.EscapeString(v.Name), html.EscapeString(v.Description), html.EscapeString(v.Price))
	b.WriteString(`<svg aria-hidden="true" viewBox="0 0 360 260" preserveAspectRatio="xMidYMid slice" fill="none" stroke="white">`)
	for j := 0; j < 21; j++ {
		fmt.Fprintf(&b, `<ellipse cx="203" cy="130" rx="%d" ry="109" transform="rotate(%d 203 130)" opacity=".24"/>`, 42+j*6, j*8)
	}
	b.WriteString("</svg>" + shelfIcon(v) + "</a>")
	for _, pick := range picks[1:min(3, len(picks))] {
		fmt.Fprintf(&b, `<a class="mu-pick" href="/apps/%s">%s<span><strong>%s</strong><small>%s</small></span></a>`, html.EscapeString(url.PathEscape(pick.OpenSlug)), shelfIcon(pick), html.EscapeString(pick.Name), html.EscapeString(pick.Price))
	}
	b.WriteString("</div>")
	return b.String()
}

func shelfIcon(v apps.Listing) string {
	return fmt.Sprintf(`<img loading="lazy" alt="" src="/apps/%s/icon.svg?v=%d">`, html.EscapeString(url.PathEscape(v.Slug)), v.Updated)
}

var appCategories = []struct{ name, tags string }{
	{"Popular", ""},
	{"Watch, read and listen", "video audio news reading podcasts radio"},
	{"Community", "social local groups community"},
	{"Games", "games game puzzle arcade"},
	{"Learning", "learning education kids"},
	{"Productivity", "productivity tools utilities"},
}

// Keep the directory in newest order unless the visitor asks for Popular.
func browseApps(items []apps.Listing, choice string) ([]apps.Listing, string) {
	for _, group := range appCategories {
		if group.name != choice {
			continue
		}
		var list []apps.Listing
		for _, v := range items {
			if choice == "Popular" {
				if v.Launches > 0 {
					list = append(list, v)
				}
				continue
			}
			for _, tag := range strings.Split(strings.ToLower(v.Tags), ",") {
				tag = strings.TrimSpace(tag)
				if tag != "" && strings.Contains(" "+group.tags+" ", " "+tag+" ") {
					list = append(list, v)
					break
				}
			}
		}
		if choice == "Popular" {
			sort.SliceStable(list, func(i, j int) bool { return list[i].Launches > list[j].Launches })
		}
		return list, choice
	}
	return items, ""
}

func categorySelect(choice string) string {
	var b strings.Builder
	b.WriteString(`<select name="category" aria-label="App category"><option value="">All apps</option>`)
	for _, group := range appCategories {
		b.WriteString("<option")
		if choice == group.name {
			b.WriteString(" selected")
		}
		b.WriteString(">" + html.EscapeString(group.name) + "</option>")
	}
	return b.String() + "</select>"
}
