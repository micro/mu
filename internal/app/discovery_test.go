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
