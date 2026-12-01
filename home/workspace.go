package home

import (
	"context"
	"html"
	"strings"

	"mu/internal/service"
	"mu/service/apps"
)

// workspace composes the existing app widget and assistant without granting
// either new capabilities. Only owned apps are offered here.
func workspace(owner, prompt string) string {
	var saved apps.CollectionResponse
	err := (apps.Server{}).Collection(service.WithAccount(context.Background(), owner), &apps.CollectionRequest{}, &saved)
	var b strings.Builder
	b.WriteString(`<div data-home-workspace data-owner="` + html.EscapeString(owner) + `" class="home-launcher"><div data-home-library><section data-home-prompt><h2>Ask Micro</h2><div data-home-prompt-slot><div>` + prompt + `</div></div></section><section data-home-resume><h2>Continue</h2><div data-home-recent class="form-actions"></div><p data-home-no-recent class="text-muted">Recently opened apps will appear here.</p></section><div class="home-launcher-heading"><h2>Apps</h2><a href="/apps">Browse apps</a></div><div class="form-actions" role="group" aria-label="App categories"><button type="button" data-home-category="all" aria-pressed="true">All</button><button type="button" data-home-category="kids" aria-pressed="false">Kids</button></div>`)

	if err != nil {
		b.WriteString(`<p>Your apps could not be loaded. Please refresh Home.</p>`)
	} else {
		b.WriteString(`<div class="home-app-grid">`)
		count := 0
		for _, a := range saved.Items {
			record := apps.GetApp(a.Slug)
			if record == nil || record.Price > 0 {
				continue
			}
			category := "other"
			for _, tag := range strings.Split(record.Tags, ",") {
				if strings.EqualFold(strings.TrimSpace(tag), "kids") {
					category = "kids"
				}
			}
			count++
			b.WriteString(`<button type="button" class="home-app-tile" data-home-app="` + html.EscapeString(a.Slug) + `" data-category="` + category + `"><img src="/apps/` + html.EscapeString(a.Slug) + `/icon.svg" width="40" height="40" alt=""><span>` + html.EscapeString(a.Name) + `</span></button>`)
		}
		b.WriteString(`</div><p data-home-empty`)
		if count > 0 {
			b.WriteString(` hidden`)
		}
		b.WriteString(`>No apps here yet. Browse apps or Ask Micro to build something for you.</p>`)
	}
	b.WriteString(`</div><section data-home-activity hidden><div class="home-launcher-heading"><button type="button" data-home-back>Back to apps</button><h2 data-home-app-title></h2><button type="button" data-home-ask>Ask Micro</button></div><iframe data-home-app-frame title="Selected app" class="home-app-canvas"></iframe></section><dialog class="home-help-drawer" aria-label="Ask Micro"><div class="home-launcher-heading"><h2>Ask Micro</h2><button type="button" data-home-help-close>Close</button></div><p class="text-muted">Include the question you want help with. Micro cannot see inside the app.</p>` + `<div data-home-help-slot></div></dialog></div>`)
	return b.String()
}
