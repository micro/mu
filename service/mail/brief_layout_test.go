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
	if strings.Count(got, `<img width="440"`) != 2 || strings.Contains(got, "tracker.invalid") || strings.Contains(got, "/prayer") || !strings.Contains(got, `<h2 style="font-size:17.5px;`) {
		t.Fatal(got)
	}
	m.Tag = "scheduled"
	if got = clientBody(m); strings.Contains(got, "<img ") {
		t.Fatal(got)
	}
}

func TestBriefMailTypographyIndependentOfGreetingAndSchedule(t *testing.T) {
	t.Setenv("MU_DOMAIN", "micro.test")
	for _, intro := range []string{"Good morning.\n\nIt’s Tuesday.\n\n## Upcoming", "Hello.", "Good morning.\n\n## Brief"} {
		m := &Message{Markdown: true, Tag: "brief", FromID: "agent@" + ConfiguredDomain(), Body: intro + "\n\n## News\n\n### A headline\n\nA paragraph.\n\n- One item"}
		got := clientBody(m)
		for _, want := range []string{`font-size:14px;line-height:1.55;max-width:620px`, `<p style="font-size:14px;`, `<li style="font-size:14px;`, `<h2 style="font-size:17.5px;`, `<h3 style="font-size:13.3px;`} {
			if !strings.Contains(got, want) {
				t.Errorf("missing %s in %s", want, got)
			}
		}
	}
}

func TestBriefMailFallbackKeepsImagesDisabled(t *testing.T) {
	t.Setenv("MU_DOMAIN", "micro.test")
	m := &Message{Markdown: true, Tag: "brief", FromID: "agent@" + ConfiguredDomain(), Body: "Hello.\n\n![Tracker](https://tracker.invalid/pixel)"}
	if got := clientBody(m); strings.Contains(got, "<img ") || !strings.Contains(got, "font-size:14px") {
		t.Fatal(got)
	}
}

func TestBriefDatedVerseAndFooter(t *testing.T) {
	t.Setenv("MU_DOMAIN", "micro.test")
	base := origin.Self()
	verse := base + "/prayer?date=2026-12-30"
	body := "Good morning.\n\nIt’s Wednesday.\n\n## Upcoming\n\n## [Daily verse](" + verse + ")\n\n> Verse text.\n\n[Manage your brief and plan](" + base + "/work?view=scheduled&event=brief)."
	got := clientBody(&Message{Markdown: true, Tag: "brief", FromID: "agent@" + ConfiguredDomain(), Body: body})
	if !strings.Contains(got, `href="`+verse+`"`) || !strings.Contains(got, `<hr style="margin:24px`) {
		t.Fatal(got)
	}
}
