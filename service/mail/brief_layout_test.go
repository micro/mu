package mail

import (
	"mu/internal/origin"
	"strings"
	"testing"
)

func TestBriefEmailPreviews(t *testing.T) {
	t.Setenv("MU_DOMAIN", "micro.test")
	base := origin.Self()
	body := "Good morning.\n\nIt’s Wednesday.\n\n## Upcoming\n\n## Image · [Dawn](" + base + "/images)\n\n![Dawn](" + base + "/images/daily/2026-12-16?size=thumb)\n\n![Watch](" + base + "/video/thumb?id=abcdef)\n\n![Tracking](https://tracker.invalid/pixel)\n\n## [Daily verse](" + base + "/prayer)"
	m := &Message{Markdown: true, Tag: "brief", FromID: "agent@" + ConfiguredDomain(), Body: body}
	got := clientBody(m)
	if strings.Count(got, `<img width="440"`) != 2 || strings.Contains(got, "tracker.invalid") || strings.Contains(got, "/prayer") || !strings.Contains(got, `<h2 style="font-size:16px;`) {
		t.Fatal(got)
	}
	m.Tag = "scheduled"
	if got = clientBody(m); strings.Contains(got, "<img ") {
		t.Fatal(got)
	}
}
