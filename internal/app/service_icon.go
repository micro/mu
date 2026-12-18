package app

import (
	"html"

	"mu/internal/service"
)

// ServiceIcon renders a service's existing glyph on a neutral tile.
func ServiceIcon(spec service.Spec) string {
	return `<span class="service-icon"><img src="/` +
		html.EscapeString(spec.NavIcon()) + `?` + html.EscapeString(Version) + `" alt="" width="24" height="24"></span>`
}
