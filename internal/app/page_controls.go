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

// ViewPicker keeps the current filter visible and sibling links available
// without scripting. LinkMenu uses the same keyboard and overflow handling.
func ViewPicker(label, active string, links []ViewLink) string {
	current := label
	for _, v := range links {
		if v.Key == active {
			current = v.Label
			break
		}
	}
	return linkPicker(label+": "+current, current, &active, links)
}

func LinkMenu(label string, links []ViewLink) string {
	return linkPicker(label, "⋯", nil, links)
}

func linkPicker(label, summary string, active *string, links []ViewLink) string {
	var b strings.Builder
	class := "action-menu view-picker"
	if active == nil {
		class = "action-menu record-actions-menu"
	}
	b.WriteString(`<details class="` + class + `"><summary class="mini-btn" aria-label="` + html.EscapeString(label) + `">` + html.EscapeString(summary) + `</summary><div class="action-menu-items">`)
	for _, v := range links {
		current := ""
		if active != nil && *active == v.Key {
			current = ` aria-current="page"`
		}
		b.WriteString(`<a class="menu-item" href="` + html.EscapeString(v.URL) + `"` + current + `>` + html.EscapeString(v.Label) + `</a>`)
	}
	return b.String() + `</div></details>`
}

// FilteredActions puts a collection's current filter and primary action on one row.
func FilteredActions(label, active string, links []ViewLink, actions string) string {
	return `<div class="form-actions">` + ViewPicker(label, active, links) + actions + `</div>`
}
