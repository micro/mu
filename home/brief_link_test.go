package home

import (
	"mu/agent"
	"mu/internal/thread"
	"mu/service/tasks"
	"strings"
	"testing"
	"time"
)

func TestTodayBriefOnlyLinksDeliveredPersonalMessage(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "home-brief-link-test"
	const ref = "<schedule-home-brief@test.example>"
	if err := agent.ScheduleBrief(owner, "07:00", "UTC", "daily", "morning", true); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 10, 9, 8, 0, 0, 0, time.UTC)
	_, err := tasks.RecordOccurrence(owner, "Morning Brief", now.Add(-time.Hour), tasks.Occurrence{Key: "today", Schedule: agent.Brief(owner).ID, MessageID: ref, State: "done"}, "Private content")
	if err != nil {
		t.Fatal(err)
	}
	th := thread.Open(owner, "mail", "brief")
	agent.Said(owner, th.ID, "Private content", ref, "Micro")
	link := todayBrief(owner, now)
	if !strings.Contains(link, "/inbox?id="+th.ID) || strings.Contains(link, "Private content") || todayBrief(owner, now.AddDate(0, 0, 1)) != "" || todayBrief("other", now) != "" {
		t.Fatal(link)
	}
}
