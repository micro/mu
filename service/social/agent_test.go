package social

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestFeedTextAtRejectsStaleAndUndatedPosts(t *testing.T) {
	now := time.Date(2026, 12, 19, 20, 0, 0, 0, time.UTC)
	posts := []*Message{
		{Author: "Politics", Content: "Old Kosovo headline", PostedAt: now.AddDate(0, -3, 0)},
		{Author: "Legacy", Content: "Undated post"},
		nil,
		{Author: "Future", Content: "Future post", PostedAt: now.Add(time.Minute)},
		{Author: "Micro", Content: "New update", PostedAt: now.Add(-time.Hour)},
		{Author: "Boundary", Content: "Exactly one day", PostedAt: now.Add(-24 * time.Hour)},
		{Author: "Old", Content: "Just too old", PostedAt: now.Add(-24*time.Hour - time.Second)},
	}
	got := feedTextAt(posts, 20, now)
	for _, want := range []string{"[2026-12-19T19:00:00Z] @Micro: New update", "Exactly one day"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
	for _, excluded := range []string{"Kosovo", "Undated", "Future", "Just too old"} {
		if strings.Contains(got, excluded) {
			t.Errorf("unexpected %q in %s", excluded, got)
		}
	}
	if got := feedTextAt(posts[:4], 20, now); got != "No social posts published in the past 24 hours." {
		t.Errorf("no fresh material returned %q", got)
	}
	if got := feedTextAt(posts, 1, now); strings.Contains(got, "Exactly one day") || !strings.Contains(got, "New update") {
		t.Errorf("limit applied before freshness filter: %s", got)
	}
	if posts[0].Content != "Old Kosovo headline" {
		t.Fatal("history modified")
	}
}

func TestFeedTextAtClipsUnicode(t *testing.T) {
	now := time.Now()
	got := feedTextAt([]*Message{{Author: "Micro", Content: strings.Repeat("文", 241), PostedAt: now}}, 1, now)
	if !utf8.ValidString(got) || !strings.Contains(got, strings.Repeat("文", 240)+"…") {
		t.Fatalf("invalid clipped post: %s", got)
	}
}
