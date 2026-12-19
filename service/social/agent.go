package social

import (
	"fmt"
	"strings"
	"time"
)

// FeedText returns a compact, model-ready snapshot of the latest social posts.
// It is the AI-first accessor behind the social agent tool.
func FeedText(limit int) string {
	return feedTextAt(Threads(), limit, time.Now())
}

// feedTextAt uses publication time rather than the age of the cache or the
// position of a post in it. Historical posts remain available on the social
// page and through search.
func feedTextAt(threads []*Message, limit int, now time.Time) string {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	cutoff := now.Add(-24 * time.Hour)

	var sb strings.Builder
	sb.WriteString("Latest social posts:\n")
	n := 0
	for _, m := range threads {
		if m == nil || m.PostedAt.IsZero() || m.PostedAt.Before(cutoff) || m.PostedAt.After(now) {
			continue
		}
		content := strings.Join(strings.Fields(m.Content), " ")
		if content == "" {
			continue
		}
		if r := []rune(content); len(r) > 240 {
			content = string(r[:240]) + "…"
		}
		fmt.Fprintf(&sb, "[%s] @%s: %s\n", m.PostedAt.UTC().Format(time.RFC3339), m.Author, content)
		n++
		if n >= limit {
			break
		}
	}
	if n == 0 {
		return "No social posts published in the past 24 hours."
	}
	return sb.String()
}
