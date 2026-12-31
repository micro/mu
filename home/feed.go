package home

import (
	"html"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/service"
	"mu/service/blog"
	"mu/service/markets"
	"mu/service/news"
	"mu/service/social"
	"mu/service/video"
	"slices"
	"strings"
)

func feedHTML(snapshot overviewSnapshot, owner string) string {
	var left, right strings.Builder
	prefs := auth.FeedSettings(owner)
	if !slices.Contains(prefs.Hidden, "brief") {
		left.WriteString(shortBrief())
	}
	if !slices.Contains(prefs.Hidden, "blog") {
		reading := blog.LatestPreview(owner)
		if reading == "" {
			reading = `<p class="text-muted">Published articles will appear here.</p>`
		}
		left.WriteString(app.PreviewCard("home-blog", "Blog", "/blog", `<div class="home-card-content">`+reading+`</div>`))
	}
	if !slices.Contains(prefs.Hidden, "social") {
		if _, ok := service.SpecFor("social"); ok {
			updates := social.UpdatesPreview()
			if updates == "" {
				updates = `<p class="text-muted">No updates yet.</p>`
			}
			left.WriteString(app.PreviewCard("home-social", "Social", "/social", updates+app.SectionLink("Post an update", "/social#social-form")))
		}
	}

	for _, spec := range feedServices() {
		if slices.Contains(prefs.Hidden, spec.Name) {
			continue
		}
		column := &left
		if spec.Name == "video" || spec.Name == "images" || spec.Name == "prayer" || spec.Name == "markets" {
			column = &right
		}
		body := snapshot.cards[spec.Name]
		switch {
		case spec.Name == "news" && len(prefs.News) != 0:
			body = news.PersonalHeadlines(prefs.News)
		case spec.Name == "video" && len(prefs.Video) != 0:
			body = video.PersonalVideos(prefs.Video)
		case spec.Name == "markets" && len(prefs.Markets) != 0:
			body = markets.PersonalPrices(prefs.Markets)
		case spec.Card.IsCached():
			body = spec.Card.Render(service.For(owner)).HTML
		}
		if body == "" {
			body = `<p class="text-muted">` + html.EscapeString(spec.Description) + `</p>`
		}
		column.WriteString(app.PreviewCard("home-service-"+spec.Name, spec.NavLabel(), spec.Page, `<div class="home-card-content">`+body+`</div>`))
	}
	if left.Len() == 0 && right.Len() == 0 {
		return `<p class="text-muted">No cards to show. <a href="` + editFeedURL + `">Edit feed</a> to add them back.</p>`
	}
	if left.Len() == 0 || right.Len() == 0 {
		return `<div class="page-stack">` + left.String() + right.String() + `</div>`
	}
	return `<div class="page-stack">` + feedColumns(left.String(), right.String()) + `</div>`
}
func feedColumns(left, right string) string {
	if left == "" || right == "" {
		return `<div class="page-stack">` + left + right + `</div>`
	}
	return `<div class="dashboard-columns feed-columns"><div class="page-stack">` + left + `</div><div class="page-stack">` + right + `</div></div>`
}
