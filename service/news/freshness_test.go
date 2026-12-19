package news

import (
	"strings"
	"testing"
	"time"

	"github.com/mmcdole/gofeed"
)

func TestNewsForRecentPublicationWindow(t *testing.T) {
	now := time.Date(2026, 12, 19, 20, 0, 0, 0, time.UTC)
	posts := []*Post{
		{Title: "historical", PostedAt: now.AddDate(0, -3, 0)},
		{Title: "undated"},
		{Title: "future", PostedAt: now.Add(time.Second)},
		nil,
		{Title: "fresh", PostedAt: now.Add(-time.Hour)},
		{Title: "boundary", PostedAt: now.Add(-24 * time.Hour)},
	}
	got := newsForRecent(posts, now)
	if len(got) != 2 || got[0].Title != "fresh" || got[1].Title != "boundary" {
		t.Fatalf("incorrect recent news: %v", got)
	}
	text := headlinesText(got, "", 30, now)
	if !strings.Contains(text, "2026-12-19T19:00:00Z") || strings.Contains(text, "historical") {
		t.Fatalf("missing timestamp or stale story: %s", text)
	}
}

func TestParsePublishTimeDoesNotInventCurrentTimestamp(t *testing.T) {
	for _, item := range []*gofeed.Item{{}, {Published: "not a date"}} {
		if got := parsePublishTime(item); !got.IsZero() {
			t.Fatalf("invented publication timestamp: %s", got)
		}
	}
	now := time.Date(2026, 12, 19, 20, 0, 0, 0, time.UTC)
	if got := parsePublishTime(&gofeed.Item{Published: now.Format(time.RFC3339)}); !got.Equal(now) {
		t.Fatalf("valid publication timestamp lost: %s", got)
	}
}
