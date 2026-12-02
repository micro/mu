package app

import (
	"encoding/json"
	"html"
	"mu/internal/service"
	"strings"
)

// RecentContext supplies trusted account and service metadata to local history.
func RecentContext(owner string) string {
	if owner == "" {
		return ""
	}
	type entry struct {
		URL   string `json:"url"`
		Title string `json:"title"`
		Icon  string `json:"icon"`
	}
	entries := []entry{}
	for _, s := range service.Specs() {
		if strings.HasPrefix(s.Page, "/") && !strings.HasPrefix(s.Page, "//") {
			entries = append(entries, entry{s.Page, s.NavLabel(), "/" + s.NavIcon()})
		}
	}
	b, _ := json.Marshal(entries)
	return `<span hidden data-recent-owner="` + html.EscapeString(owner) + `"></span><script type="application/json" data-recent-services>` + string(b) + `</script>`
}

// RecentItem marks a successfully opened resource outside the standard shell.
func RecentItem(kind, title, path, icon string) string {
	return `<span hidden data-recent-kind="` + html.EscapeString(kind) + `" data-recent-title="` + html.EscapeString(title) + `" data-recent-url="` + html.EscapeString(path) + `" data-recent-icon="` + html.EscapeString(icon) + `"></span>`
}
