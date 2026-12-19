package modbot

import (
	"fmt"
	"testing"
	"time"

	"mu/agent/micro"
	"mu/internal/auth"
	"mu/internal/event"
	"mu/internal/flag"
	"mu/service/blog"
	"mu/service/events"
)

func TestDurableQueueBudgetAndUnchangedInputs(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	inputs := map[string]event.PublicationContent{}
	for i := 0; i < maxCalls+2; i++ {
		id := fmt.Sprint(i)
		inputs[id] = event.PublicationContent{Kind: "post", ID: id, Owner: "owner", Revision: "r1", Text: "Public writing"}
	}
	if err := edit(func(s *store) bool {
		for _, c := range inputs {
			add(s, c, false, now)
			add(s, c, false, now)
		}
		return true
	}); err != nil {
		t.Fatal(err)
	}
	calls := 0
	r := runner{canAsk: func() bool { return true }, classify: func(_, _ string) (string, error) { calls++; return "OK", nil }, current: func(v Review) (event.PublicationContent, bool) { c, ok := inputs[v.ID]; return c, ok }, hide: func(event.PublicationContent, string) (bool, error) {
		t.Fatal("cleared content hidden")
		return false, nil
	}, notify: func(Review) error { t.Fatal("unexpected notice"); return nil }}
	for _, at := range []time.Time{now, now.Add(time.Minute)} {
		if err := drain(at, r); err != nil {
			t.Fatal(err)
		}
	}
	if calls != maxCalls {
		t.Fatalf("model calls %d", calls)
	}
	// The next hourly pass reads the persisted checkpoint and processes only the remainder.
	if err := drain(now.Add(time.Hour), r); err != nil {
		t.Fatal(err)
	}
	if calls != len(inputs) {
		t.Fatalf("didn't process backlog: %d", calls)
	}
	if err := drain(now.Add(2*time.Hour), r); err != nil {
		t.Fatal(err)
	}
	if calls != len(inputs) {
		t.Fatal("unchanged input charged again")
	}
	c := inputs["0"]
	if err := edit(func(s *store) bool { add(s, c, true, now); add(s, c, true, now); return true }); err != nil {
		t.Fatal(err)
	}
	if err := drain(now.Add(3*time.Hour), r); err != nil {
		t.Fatal(err)
	}
	if calls != len(inputs)+1 {
		t.Fatal("report did not receive exactly one reconsideration")
	}
}
func TestReviewNeverUsesPrivateOrStaleSource(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	blog.Load()
	p, err := blog.CreatePostRecord("Public", "A normal public article for a moderation review. More than fifty characters.", "Owner", "ref-owner", "", false)
	if err != nil {
		t.Fatal(err)
	}
	private, err := blog.CreatePostRecord("Private", "A private article must never be supplied to a moderation model. More than fifty characters.", "Owner", "ref-owner", "", true)
	if err != nil {
		t.Fatal(err)
	}
	c, _ := blog.ModerationPublication("post", p.ID)
	if err := ingest(event.Record{Type: event.ContentPublished, Service: "post", Account: c.Owner, Resource: c.ID, Version: c.Revision}); err != nil {
		t.Fatal(err)
	}
	if err := ingest(event.Record{Type: event.ContentReported, Service: "post", Account: "reporter", Resource: private.ID}); err != nil {
		t.Fatal(err)
	}
	_, list, err := Snapshot()
	if err != nil || len(list) != 1 {
		t.Fatalf("private content entered queue: %v %+v", err, list)
	}
	stale := c
	stale.Revision = "stale"
	if hidden, err := hide(stale, "HARMFUL"); hidden || err != nil {
		t.Fatal("stale moderation action")
	}
	bad, err := blog.CreatePostRecord("Safety test", "This deliberately contains fuck for the deterministic moderation boundary.", "Owner", "ref-owner", "", false)
	if err != nil {
		t.Fatal(err)
	}
	bc, _ := blog.ModerationPublication("post", bad.ID)
	_ = ingest(event.Record{Type: event.ContentPublished, Service: "post", Account: bc.Owner, Resource: bc.ID, Version: "stale"})
	if flag.IsHidden("post", bad.ID) {
		t.Fatal("stale hide")
	}
	if err := ingest(event.Record{Type: event.ContentPublished, Service: "post", Account: bc.Owner, Resource: bc.ID, Version: bc.Revision}); err != nil {
		t.Fatal(err)
	}
	if !flag.IsHidden("post", bad.ID) {
		t.Fatal("current deterministic violation was not hidden")
	}
	if err := flag.ApproveRevision("post", p.ID, c.Revision); err != nil {
		t.Fatal(err)
	}
	if hidden, err := hide(c, "HARMFUL"); hidden || err != nil {
		t.Fatal("operator approval overwritten")
	}
	if flag.IsApprovedRevision("post", p.ID, "new-revision") {
		t.Fatal("historical approval bypassed changed content")
	}
}
func TestSystemScheduleAndIdentity(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	register()
	a := micro.Get(ID)
	if a == nil || !a.NoTools || len(a.Tools) != 0 {
		t.Fatal("Modbot not registered with no tools")
	}
	now := time.Date(2026, 12, 19, 12, 15, 0, 0, time.UTC)
	if err := EnsureSchedule(now); err != nil {
		t.Fatal(err)
	}
	if err := EnsureSchedule(now.Add(2 * time.Hour)); err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range events.List(auth.MicroID) {
		if e.ID == ScheduleID {
			n++
			if e.Kind != ScheduleKind || !e.When.Equal(now.Truncate(time.Hour).Add(time.Hour)) {
				t.Fatalf("schedule reset: %+v", e)
			}
		}
	}
	if n != 1 {
		t.Fatalf("expected one schedule: %d", n)
	}
}
func TestInterruptedReviewIsNotPaidAgain(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	now := time.Now().UTC()
	c := event.PublicationContent{Kind: "app", ID: "interrupted-app", Owner: "owner", Revision: "1"}
	if err := edit(func(s *store) bool {
		add(s, c, false, now)
		v := s.Reviews[key(c)]
		v.Status = "reviewing"
		v.Attempts = 1
		s.Reviews[v.Key] = v
		return true
	}); err != nil {
		t.Fatal(err)
	}
	if err := drain(now, runner{canAsk: func() bool { t.Fatal("model retried"); return true }}); err != nil {
		t.Fatal(err)
	}
	_, rows, err := Snapshot()
	if err != nil || len(rows) != 1 || rows[0].Status != "manual" {
		t.Fatalf("interrupted review lost: %v %+v", err, rows)
	}
}
