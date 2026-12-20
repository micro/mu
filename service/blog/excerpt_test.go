package blog

import (
	"strings"
	"testing"
)

func TestExcerptIsPlainBoundedText(t *testing.T) {
	got := Excerpt("# A title\n\nAn **important** point & more. [Read](https://example.com)")
	if !strings.Contains(got, "important") || !strings.Contains(got, "& more") || strings.Contains(got, "**") || strings.Contains(got, "https://") || strings.Contains(got, "<p>") {
		t.Fatal(got)
	}
	if len([]rune(Excerpt(strings.Repeat("文", 500)))) > 261 {
		t.Fatal("unbounded excerpt")
	}
	if !strings.Contains(postExcerpt("One & two"), "&amp;") {
		t.Fatal("HTML preview lost escaping")
	}
}
