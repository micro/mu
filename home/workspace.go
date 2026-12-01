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
	b.WriteString(`<div class="home-workspace" data-home-workspace><section class="record-card home-activity"><div class="form-actions"><h2>Apps</h2><a href="/apps">Browse apps</a></div>`)
	if err != nil {
		b.WriteString(`<p>Your apps could not be loaded. Try refreshing Home.</p>`)
	} else if len(saved.Items) == 0 {
		b.WriteString(`<p>Use a small app here while you talk to Micro. Ask it to build something for you, or browse apps.</p>`)
	} else {
		b.WriteString(`<label for="home-app">Choose an app</label><select id="home-app"><option value="">Select an app</option>`)
		for _, a := range saved.Items {
			// Paid apps retain their existing price review flow outside the widget.
			record := apps.GetApp(a.Slug)
			if record == nil || record.Price > 0 {
				continue
			}
			b.WriteString(`<option value="` + html.EscapeString(a.Slug) + `">` + html.EscapeString(a.Name) + `</option>`)
		}
		b.WriteString(`</select><p data-home-app-empty>Choose an app to get started. It stays open while you chat.</p><iframe data-home-app-frame hidden title="Selected app" class="home-app-frame"></iframe><div class="form-actions"><a data-home-app-open hidden target="_blank" rel="noopener">Open separately</a><button type="button" data-home-app-close hidden>Close app</button></div>`)
	}
	b.WriteString(`</section><section class="home-assistant" aria-label="Assistant"><p class="text-muted">Ask for help or describe what you want to make. To discuss an exercise, include its question in your message.</p>` + prompt + `</section></div>`)
	return b.String()
}
