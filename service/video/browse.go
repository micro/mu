package video

import (
	"fmt"
	"html"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/data"
)

func browse(r *http.Request, all map[string]Channel) string {
	category := r.URL.Query().Get("category")
	categories := []string{}
	seenCat := map[string]bool{}
	seen := map[string]bool{}
	items := []*Result{}
	feed := map[*Result]string{}
	for cat, ch := range all {
		if !seenCat[cat] {
			seenCat[cat] = true
			categories = append(categories, cat)
		}
		for _, v := range ch.Videos {
			if !suitable(v) || seen[v.ID] || category != "" && category != cat {
				continue
			}
			seen[v.ID] = true
			items = append(items, v)
			feed[v] = cat
		}
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Published.Equal(items[j].Published) {
			return items[i].ID < items[j].ID
		}
		return items[i].Published.After(items[j].Published)
	})
	if category == "" {
		latest := make([]*Result, 0)
		covered := map[string]bool{}
		for _, v := range items {
			// The enclosing feed is present even in legacy caches without metadata.
			key := feed[v]
			if !covered[key] {
				latest = append(latest, v)
				covered[key] = true
			}
		}
		items = latest
	}
	page, start, end := app.ReadingPage(r, len(items), 9)
	var b strings.Builder
	b.WriteString(recentVideos(r))
	b.WriteString(app.ReadingFilters("/video", category, categories))
	if category == "" {
		b.WriteString(`<h2>Latest</h2>`)
	}
	b.WriteString(`<div class="video-grid">`)
	if len(items) == 0 {
		b.WriteString(`<p>No videos in this category yet.</p>`)
	}
	for _, v := range items[start:end] {
		b.WriteString(`<article id="reading-` + html.EscapeString("video_"+v.ID) + `" class="reading-row"><a href="/video?id=` + url.QueryEscape(v.ID) + `"><img src="` + html.EscapeString(thumbSrc(v.ID, v.Thumbnail)) + `" loading="lazy" alt=""><h3>` + html.EscapeString(v.Title) + `</h3></a><div class="reading-meta">` + channelLink(v.Channel, v.ChannelID) + " · " + html.EscapeString(app.TimeAgo(v.Published)) + ` · <a href="/video?id=` + url.QueryEscape(v.ID) + `&amp;audio=1">Audio only</a></div>` + app.ReadingActions(r, "video_"+v.ID) + `</article>`)
	}
	body := b.String() + `</div>` + app.ReadingPages("/video", category, page, len(items), 9)
	if _, acc := auth.TrySession(r); acc == nil {
		return `<div class="form-actions"><a href="/login?redirect=%2Fvideo">Sign in to search videos</a></div>` + body
	}
	return fmt.Sprintf(Template, "", body)
}

// channelLink keeps channel names selectable on every video surface.
func channelLink(name, id string) string {
	label := html.EscapeString(name)
	if id == "" {
		return label
	}
	if label == "" {
		label = "YouTube channel"
	}
	return `<a href="/video?channel=` + html.EscapeString(url.QueryEscape(id)) + `">` + label + `</a>`
}

func watchInfo(id string) (string, string, string) {
	e := data.ByID("video_" + id)
	if e == nil || e.Owner != "" || e.Type != data.KindVideo {
		return "Video", "", ""
	}
	channel, _ := e.Metadata["channel"].(string)
	channelID, _ := e.Metadata["channel_id"].(string)
	return e.Title, channel, channelID
}

// indexVideo gives every fetched video's watch page the same reading metadata,
// whether it came from a preset feed, search, playlist or channel. No extra fetch.
func indexVideo(v *Result) {
	if !suitable(v) || !validVideoID.MatchString(v.ID) {
		return
	}
	if err := data.IndexSync("video_"+v.ID, data.KindVideo, v.Title, v.Description, map[string]any{
		"url": "/video?id=" + url.QueryEscape(v.ID), "category": v.Category, "channel": v.Channel,
		"channel_id": v.ChannelID, "posted_at": v.Published, "thumbnail": v.Thumbnail,
	}); err != nil {
		app.Log("video", "Indexing fetched video: %v", err)
	}
}
