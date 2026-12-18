package app

import (
	"html"

	"mu/internal/service"
)

// ServiceIcon renders a service's existing glyph on a tinted tile.
func ServiceIcon(spec service.Spec) string {
	tone := "slate"
	switch spec.Name {
	case "mail", "chat", "contacts", "groups", "notify", "sms", "social", "stream", "users", "whatsapp":
		tone = "blue"
	case "apps", "audio", "browser", "images", "video", "web":
		tone = "violet"
	case "events", "files", "docs", "notes", "tasks", "bookmarks":
		tone = "amber"
	case "places", "maps", "flights", "routes", "transit", "weather", "prayer", "islam", "food":
		tone = "green"
	case "blog", "news", "markets", "wallet", "trade", "hazards":
		tone = "rose"
	}
	return `<span class="service-icon" data-icon-tone="` + tone + `"><img src="/` +
		html.EscapeString(spec.NavIcon()) + `?` + html.EscapeString(Version) + `" alt="" width="24" height="24"></span>`
}
