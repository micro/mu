package home

import (
	"fmt"
	"html"
	"maps"
	"net/http"
	"slices"
	"strings"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/service"
	"mu/service/markets"
	"mu/service/news"
	"mu/service/video"
)

const feedURL = "/home?view=feed"
const editFeedURL = feedURL + "&amp;edit=1"

func feedCardOptions() map[string]string {
	cards := map[string]string{"brief": "Brief", "blog": "Blog"}
	if _, ok := service.SpecFor("social"); ok {
		cards["social"] = "Social"
	}
	for _, spec := range feedServices() {
		cards[spec.Name] = spec.NavLabel()
	}
	return cards
}

func feedSettingsPage(r *http.Request, owner string) string {
	p := auth.FeedSettings(owner)
	var b strings.Builder
	b.WriteString(`<form class="form record-editor feed-editor" action="` + editFeedURL + `" method="post">` + app.CSRFField(auth.CSRFToken(r)))
	b.WriteString(`<p class="feed-editor-description">Choose what appears in your Feed. Leave sources, channels or symbols unchecked to keep the default selection for that group.</p><div class="feed-editor-grid">`)
	writeFeedChoices(&b, "hidden", "Cards to hide", feedCardOptions(), p.Hidden)
	writeFeedChoices(&b, "news", "News sources", news.FeedSources(), p.News)
	writeFeedChoices(&b, "video", "Video channels", video.FeedChannels(), p.Video)
	writeFeedChoices(&b, "markets", "Market symbols", markets.FeedSymbols(), p.Markets)
	b.WriteString(`</div><div class="form-actions"><button name="action" value="save">Save feed</button><button class="btn-quiet" name="action" value="reset">Reset to defaults</button></div></form>`)
	return app.EditorPage(feedURL, "Back to Feed", b.String())
}

func writeFeedChoices(b *strings.Builder, field, title string, options map[string]string, selected []string) {
	if len(options) == 0 {
		return
	}
	keys := slices.Collect(maps.Keys(options))
	slices.SortFunc(keys, func(a, b string) int { return strings.Compare(options[a], options[b]) })
	fmt.Fprintf(b, `<fieldset><legend>%s</legend>`, title)
	for _, key := range keys {
		checked := ""
		if slices.Contains(selected, key) {
			checked = " checked"
		}
		fmt.Fprintf(b, `<label class="check-label"><input type="checkbox" name="%s" value="%s"%s><span>%s</span></label>`,
			field, html.EscapeString(key), checked, html.EscapeString(options[key]))
	}
	b.WriteString(`</fieldset>`)
}

func feedSelection(values []string, options map[string]string) []string {
	var selected []string
	for _, value := range values {
		if _, ok := options[value]; ok && !slices.Contains(selected, value) {
			selected = append(selected, value)
		}
	}
	return selected
}

func saveFeedSettings(w http.ResponseWriter, r *http.Request, owner string) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := r.ParseForm(); err != nil {
		app.BadRequest(w, r, "Invalid Feed settings form")
		return
	}
	if !auth.StrictCSRF(r) {
		http.Error(w, "Invalid form token", http.StatusForbidden)
		return
	}
	var p auth.FeedPreferences
	switch r.PostForm.Get("action") {
	case "save":
		p = auth.FeedPreferences{
			Hidden:  feedSelection(r.PostForm["hidden"], feedCardOptions()),
			News:    feedSelection(r.PostForm["news"], news.FeedSources()),
			Video:   feedSelection(r.PostForm["video"], video.FeedChannels()),
			Markets: feedSelection(r.PostForm["markets"], markets.FeedSymbols()),
		}
	case "reset":
	default:
		app.BadRequest(w, r, "Invalid Feed settings action")
		return
	}
	if err := auth.UpdateFeedSettings(owner, func(current *auth.FeedPreferences) { *current = p }); err != nil {
		app.Error(w, r, http.StatusInternalServerError, "Could not save your Feed")
		return
	}
	http.Redirect(w, r, feedURL, http.StatusSeeOther)
}
