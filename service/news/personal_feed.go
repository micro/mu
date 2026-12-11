package news

import (
	"fmt"
	htmlpkg "html"
	"net/url"
	"slices"
	"sort"
	"strings"
)

// FeedSources pairs the bundled feed's stable category key with its publisher.
func FeedSources() map[string]string {
	mutex.RLock()
	defer mutex.RUnlock()
	out := make(map[string]string, len(feeds))
	for key, address := range feeds {
		u, err := url.Parse(address)
		if err == nil {
			out[key] = strings.TrimPrefix(strings.TrimPrefix(u.Hostname(), "www."), "feeds.") + " · " + key
		}
	}
	return out
}

func PersonalHeadlines(sources []string) string {
	items := GetFeed()
	sort.SliceStable(items, func(i, j int) bool { return items[i].PostedAt.After(items[j].PostedAt) })
	var b strings.Builder
	b.WriteString(`<div class="preview-rows">`)
	shown := 0
	for _, item := range items {
		if !slices.Contains(sources, item.Category) {
			continue
		}
		u, err := url.Parse(item.URL)
		if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
			continue
		}
		fmt.Fprintf(&b, `<article class="preview-entry"><h3><a href="%s">%s</a></h3><p>%s</p></article>`,
			htmlpkg.EscapeString(u.String()), htmlpkg.EscapeString(item.Title), htmlpkg.EscapeString(item.Description))
		shown++
		if shown == 5 {
			break
		}
	}
	if shown == 0 {
		return `<p class="text-muted">No recent stories from your selected sources.</p>`
	}
	return b.String() + `</div>`
}
