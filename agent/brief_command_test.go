package agent

import (
	"mu/internal/auth"
	"mu/internal/thread"
	"mu/service/tasks"
	"strings"
	"testing"
	"time"
)

func TestBriefCommand(t *testing.T) {
	const owner = "brief_lookup"
	opts := QueryOpts{interactive: true}
	for _, q := range []string{"latest brief", "Show me the latest brief.", "What’s today's brief?", "Can you send me the world brief please?", "daily briefing"} {
		text, ok := briefCommand(owner, q, opts)
		if !ok || !strings.Contains(text, worldBrief().Text) {
			t.Fatalf("%s: %q", q, text)
		}
	}
	for _, q := range []string{"brief me on the news", "latest headlines", "send the latest brief to James", "summarise my brief", "show me the latest brief and my email", "write a brief"} {
		if _, ok := briefCommand(owner, q, opts); ok {
			t.Fatal(q)
		}
	}
	for _, o := range []QueryOpts{{}, {interactive: true, Public: true}, {interactive: true, NoTools: true}, {interactive: true, Tools: []string{"news"}}, {interactive: true, Extra: "attachment"}} {
		if _, ok := briefCommand(owner, "latest brief", o); ok {
			t.Fatal("unexpected direct read")
		}
	}
}

func TestWhatsAppBriefAsk(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "wa_brief_test"
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true, Admin: true})
	defer auth.RemoveAccountForTest(owner)
	got, err := Ask(AskRequest{Account: owner, Client: thread.WhatsAppClient, Thread: "fixture", Text: "Show me the latest brief", Trigger: "sms"})
	if err != nil || !strings.Contains(got.Text, worldBrief().Text) || got.Thread == "" {
		t.Fatal(got, err)
	}
	if rows := thread.Messages(owner, got.Thread, 2); len(rows) != 2 || rows[1].Text != got.Text {
		t.Fatal("missing conversation")
	}
}

func TestPersonalBriefCommand(t *testing.T) {
	const owner = "brief_private_test"
	old := auth.SubscriptionTier
	auth.SubscriptionTier = func(string) string { return "starter" }
	defer func() { auth.SubscriptionTier = old }()
	if err := scheduleBrief(owner, "07:30", "Europe/London", "daily", "morning", false, false, false); err != nil {
		t.Fatal(err)
	}
	e := Brief(owner)
	if e == nil {
		t.Fatal("no schedule")
	}
	_, err := tasks.RecordOccurrence(owner, "Morning brief", time.Now().Add(-time.Hour), tasks.Occurrence{Key: "saved", Schedule: e.ID, State: "done"}, "Saved personal edition")
	if err != nil {
		t.Fatal(err)
	}
	text, ok := briefCommand(owner, "read me my morning brief", QueryOpts{interactive: true})
	if !ok || !strings.Contains(text, "Saved personal edition") {
		t.Fatal(text)
	}
	if personalBrief("other_person").Available {
		t.Fatal("cross-account read")
	}
}

func BenchmarkBriefRequest(b *testing.B) {
	for b.Loop() {
		if !briefRequest.MatchString("show me the latest brief") {
			b.Fatal("miss")
		}
	}
}
