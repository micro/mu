package news

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"mu/internal/data"
	"mu/internal/linkmeta"
)

func TestArticleViewSavedText(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if !data.UseSQLite {
		t.Skip("requires synchronous index")
	}
	t.Run("ReminderVerseReader", testReminderVerseReader)
	const uri = "https://example.test/reader"
	const id = "news-reader-example"
	meta := map[string]any{"url": uri, "description": "Short teaser", "content_kind": "source excerpt"}
	data.Index(id, data.KindNews, "A headline", "Indexed copy", meta)
	defer data.Unindex(id)
	read := func(accept string) string {
		r := httptest.NewRequest("GET", "/news?id="+id, nil)
		r.Header.Set("Accept", accept)
		w := httptest.NewRecorder()
		Handler(w, r)
		if w.Code != 200 {
			t.Fatal(w.Code)
		}
		return w.Body.String()
	}
	if s := read("text/html"); !strings.Contains(s, "Indexed copy") || !strings.Contains(s, "Read Original") {
		t.Fatal("missing indexed source or attribution")
	}
	if err := linkmeta.Save(uri, &Metadata{Content: "<p>First &amp; second.</p><script>unwanted()</script><p>Next paragraph.</p>", Summary: "Highlights <img onerror=bad>", Comments: "discussion-only"}); err != nil {
		t.Fatal(err)
	}
	s := read("text/html")
	for _, want := range []string{"AI Summary", "Highlights &lt;img", "<p>First &amp; second.</p><p>Next paragraph.</p>", "Read Original"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %s", want)
		}
	}
	for _, bad := range []string{"unwanted()", "<img onerror=bad>", "discussion-only", "Indexed copy", "Short teaser"} {
		if strings.Contains(s, bad) {
			t.Errorf("unexpected %s", bad)
		}
	}
	var result struct{ Content string }
	if err := json.Unmarshal([]byte(read("application/json")), &result); err != nil || result.Content != "First & second.\n\nNext paragraph." {
		t.Fatal(result, err)
	}
}
func TestArticleSourceDeduplication(t *testing.T) {
	for _, s := range []string{"Title", "Short teaser", "Summary", "Short teaser Summary"} {
		if distinctBody(s, "Short teaser", "Summary", "Title") != "" {
			t.Errorf("duplicate %q", s)
		}
	}
}

func testReminderVerseReader(t *testing.T) {
	const uri = "https://reminder.dev/quran/20#78"
	const id = "verse-reader-example"
	if err := linkmeta.Save(uri, &Metadata{Content: "whole chapter", Summary: "chapter summary"}); err != nil {
		t.Fatal(err)
	}
	data.Index(id, data.KindNews, "Ta-Ha 20:78", "indexed chapter", map[string]any{"url": uri, "description": "specific verse", "content_kind": "source excerpt", "summary": "cached chapter"})
	defer data.Unindex(id)
	if text, err := ArticleText(id); err != nil || !strings.Contains(text, "specific verse") || strings.Contains(text, "chapter") {
		t.Fatal(text, err)
	}
	for _, accept := range []string{"text/html", "application/json"} {
		r := httptest.NewRequest("GET", "/news?id="+id, nil)
		r.Header.Set("Accept", accept)
		w := httptest.NewRecorder()
		Handler(w, r)
		if s := w.Body.String(); !strings.Contains(s, "specific verse") || strings.Contains(s, "chapter") {
			t.Fatal(accept, "wrong passage")
		}
	}
}
