package app

import (
	"encoding/json"
	"html"
	"strings"
)

// DiscoveryMetadata is opt-in: only a handler which has proved that a record
// is public should supply it. Do not infer this from a page title/description,
// which may contain private data.
type DiscoveryMetadata struct {
	Canonical      string
	Title          string
	Description    string
	Feed           string
	Type           string
	Image          string
	ImageAlt       string
	SiteName       string
	StructuredData map[string]any
}

// PublicConsoleHTML renders an explicitly public, signed-out console page with
// sharing metadata. Callers must not pass private or account-scoped content.
func PublicConsoleHTML(title, body string, metadata *DiscoveryMetadata, returnTo ...string) string {
	return discoveryHead(ConsoleHTML(title, body, nil, returnTo...), metadata)
}

func discoveryHead(page string, m *DiscoveryMetadata) string {
	if m == nil {
		return page
	}
	var head strings.Builder
	attr := html.EscapeString
	if m.Canonical != "" {
		head.WriteString(`<link rel="canonical" href="` + attr(m.Canonical) + `"><meta property="og:url" content="` + attr(m.Canonical) + `">`)
	}
	if m.Title != "" {
		head.WriteString(`<meta property="og:title" content="` + attr(m.Title) + `">`)
	}
	if m.Description != "" {
		head.WriteString(`<meta name="description" content="` + attr(m.Description) + `"><meta property="og:description" content="` + attr(m.Description) + `">`)
	}
	if m.Type != "" {
		head.WriteString(`<meta property="og:type" content="` + attr(m.Type) + `">`)
	}
	if m.SiteName != "" {
		head.WriteString(`<meta property="og:site_name" content="` + attr(m.SiteName) + `">`)
	}
	if m.Image != "" {
		head.WriteString(`<meta property="og:image" content="` + attr(m.Image) + `"><meta name="twitter:card" content="summary_large_image"><meta name="twitter:image" content="` + attr(m.Image) + `">`)
		if m.ImageAlt != "" {
			head.WriteString(`<meta property="og:image:alt" content="` + attr(m.ImageAlt) + `"><meta name="twitter:image:alt" content="` + attr(m.ImageAlt) + `">`)
		}
		if m.Title != "" {
			head.WriteString(`<meta name="twitter:title" content="` + attr(m.Title) + `">`)
		}
		if m.Description != "" {
			head.WriteString(`<meta name="twitter:description" content="` + attr(m.Description) + `">`)
		}
	}
	if m.Feed != "" {
		head.WriteString(`<link rel="alternate" type="application/rss+xml" title="Blog" href="` + attr(m.Feed) + `">`)
	}
	// encoding/json escapes HTML-sensitive characters including a possible
	// </script> from a user's title. The script contains inert JSON, not JS.
	if m.StructuredData != nil {
		if payload, err := json.Marshal(m.StructuredData); err == nil {
			head.WriteString(`<script type="application/ld+json">` + string(payload) + `</script>`)
		}
	}
	return strings.Replace(page, "</head>", head.String()+"</head>", 1)
}
