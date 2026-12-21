package app

import (
	"html"
	"strings"
)

// ViewLink is a destination within a page or a filter over its contents.
type ViewLink struct{ Key, Label, URL string }

// ViewNavigation renders both levels of page navigation through one component.
// Filters are compact; page tabs have an underline identifying the current view.
func ViewNavigation(label, active string, links []ViewLink, filter bool) string {
	class := "view-tabs"
	if filter {
		class = "view-filters"
	}
	var b strings.Builder
	b.WriteString(`<nav class="` + class + `" aria-label="` + html.EscapeString(label) + `">`)
	for _, link := range links {
		current := ""
		if link.Key == active {
			current = ` aria-current="page"`
		}
		b.WriteString(`<a href="` + html.EscapeString(link.URL) + `"` + current + `>` + html.EscapeString(link.Label) + `</a>`)
	}
	b.WriteString(`</nav>`)
	return b.String()
}

// PageControls keeps sibling tabs first, followed by description and
// contextual controls, before the collection or editor.
func PageControls(description, tabs, controls string) string {
	if description == "" && tabs == "" && controls == "" {
		return ""
	}
	body := `<div class="page-controls">` + tabs
	if description != "" {
		body += `<p class="text-muted">` + html.EscapeString(description) + `</p>`
	}
	if controls != "" {
		body += `<div class="view-controls">` + controls + `</div>`
	}
	return body + `</div>`
}

// AppViews separates personal use, discovery and the curated Kids experience.
func AppViews(active string) string {
	return ViewNavigation("App views", active, []ViewLink{
		{Key: "explore", Label: "Explore", URL: "/apps"},
		{Key: "mine", Label: "My apps", URL: "/apps?view=mine"},
		{Key: "kids", Label: "Kids", URL: "/home?view=kids"},
	}, false)
}
