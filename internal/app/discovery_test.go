package app

import (
	"strings"
	"testing"
)

func TestDiscoveryMetadataEscapesAuthorInput(t *testing.T) {
	input := `"><script>alert(1)</script>`
	html := discoveryHead("<head></head>", &DiscoveryMetadata{Title: input, Canonical: "https://example.test/article", StructuredData: map[string]any{"headline": input}})
	if strings.Contains(html, input) || strings.Count(html, "<script") != 1 || !strings.Contains(html, `\u003cscript\u003e`) || !strings.Contains(html, `&lt;script&gt;`) {
		t.Fatal(html)
	}
	if discoveryHead("<head></head>", nil) != "<head></head>" {
		t.Fatal("private metadata inferred")
	}
}

func TestPublicDiscoverySharingImage(t *testing.T) {
	page := PublicConsoleHTML("Home", "<p>Public content</p>", &DiscoveryMetadata{
		Title:       "Micro",
		Description: "A personal AI workspace",
		Canonical:   "https://example.test/",
		Image:       "https://example.test/workspace-preview.png",
		ImageAlt:    `Workspace "overview"`,
		SiteName:    "Micro",
		Type:        "website",
	})
	head, _, _ := strings.Cut(page, "</head>")
	for _, want := range []string{
		`<meta property="og:site_name" content="Micro">`,
		`<meta property="og:image" content="https://example.test/workspace-preview.png">`,
		`<meta property="og:image:alt" content="Workspace &#34;overview&#34;">`,
		`<meta name="twitter:card" content="summary_large_image">`,
		`<meta name="twitter:image" content="https://example.test/workspace-preview.png">`,
		`<meta name="twitter:title" content="Micro">`,
		`<meta name="twitter:description" content="A personal AI workspace">`,
	} {
		if !strings.Contains(head, want) {
			t.Fatalf("missing %s", want)
		}
	}
	if strings.Contains(ConsoleHTML("Private", "<p>Private content</p>", nil), "og:image") {
		t.Fatal("inferred an image on ordinary console page")
	}
}
