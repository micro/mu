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

func TestUnavailableInferenceDoesNotStarveLocalTransitions(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	now := time.Date(2026, 12, 19, 13, 0, 0, 0, time.UTC)
	inputs := map[string]event.PublicationContent{}
	if err := edit(func(s *store) bool {
		for i := 0; i < maxBatch+1; i++ {
			id := fmt.Sprintf("ordinary-%02d", i)
			inputs[id] = event.PublicationContent{Kind: "post", ID: id, Owner: "owner", Revision: "r1", Text: "Ordinary public writing"}
			k := fmt.Sprintf("a-%02d", i)
			s.Reviews[k] = Review{Key: k, Kind: "post", ID: id, Owner: "owner", Revision: "r1", Status: "pending", Created: now, Updated: now.Add(-time.Hour)}
		}
		inputs["deterministic"] = event.PublicationContent{Kind: "post", ID: "deterministic", Owner: "owner", Revision: "r1", Text: "This contains fuck for the deterministic boundary."}
		s.Reviews["z-deterministic"] = Review{Key: "z-deterministic", Kind: "post", ID: "deterministic", Owner: "owner", Revision: "r1", Status: "decision", Verdict: "HARMFUL", Created: now}
		inputs["notice"] = event.PublicationContent{Kind: "post", ID: "notice", Owner: "owner", Revision: "r1", Text: "Already hidden"}
		s.Reviews["z-notice"] = Review{Key: "z-notice", Kind: "post", ID: "notice", Owner: "owner", Revision: "r1", Status: "notice", Verdict: "HARMFUL", Created: now}
		return true
	}); err != nil {
		t.Fatal(err)
	}
	if err := flag.AdminFlag("post", "notice", "operator"); err != nil {
		t.Fatal(err)
	}
	hidden := map[string]bool{}
	noticed := map[string]bool{}
	inspected := map[string]int{}
	inspections := 0
	r := runner{
		canAsk: func() bool { return false },
		classify: func(_, _ string) (string, error) {
			t.Fatal("model called without a provider")
			return "", nil
		},
		current: func(v Review) (event.PublicationContent, bool) {
			inspections++
			inspected[v.ID]++
			c, ok := inputs[v.ID]
			return c, ok
		},
		hide: func(c event.PublicationContent, _ string) (bool, error) {
			hidden[c.ID] = true
			return true, flag.AdminFlag(c.Kind, c.ID, "modbot-test")
		},
		notify: func(v Review) error {
			noticed[v.ID] = true
			return nil
		},
	}
	if err := drain(now, r); err != nil {
		t.Fatal(err)
	}
	if !hidden["deterministic"] || !noticed["deterministic"] || !noticed["notice"] {
		t.Fatalf("local transitions were starved: hidden=%v noticed=%v", hidden, noticed)
	}
	if inspections != maxBatch {
		t.Fatalf("inspected %d sources, want bounded batch %d", inspections, maxBatch)
	}
	if err := drain(now.Add(time.Hour), r); err != nil {
		t.Fatal(err)
	}
	if inspected["ordinary-32"] == 0 {
		t.Fatal("persisted inspection order did not advance to later pending content")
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

func TestAppClearancePersistsWithoutReclassifying(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	now := time.Date(2030, 1, 1, 10, 0, 0, 0, time.UTC)
	c := event.PublicationContent{Kind: "app", ID: "approval-decision-test", Owner: "owner", Revision: "revision", Text: "Useful app"}
	if err := edit(func(s *store) bool { return add(s, c, false, now) }); err != nil {
		t.Fatal(err)
	}
	calls, approvals := 0, 0
	r := runner{canAsk: func() bool { return true }, classify: func(string, string) (string, error) { calls++; return "OK", nil },
		current: func(Review) (event.PublicationContent, bool) { return c, true },
		approve: func(event.PublicationContent) (bool, error) {
			approvals++
			if approvals == 1 {
				return false, fmt.Errorf("temporary storage error")
			}
			return true, nil
		},
		hide: func(event.PublicationContent, string) (bool, error) {
			t.Fatal("positive decision hid content")
			return false, nil
		}}
	if err := drain(now, r); err == nil {
		t.Fatal("expected durable approval failure")
	}
	if err := drain(now.Add(time.Hour), r); err != nil {
		t.Fatal(err)
	}
	_, rows, err := Snapshot()
	if err != nil || len(rows) != 1 || rows[0].Status != "cleared" || calls != 1 || approvals != 2 {
		t.Fatalf("decision not resumed exactly: %+v %v calls=%d approvals=%d", rows, err, calls, approvals)
	}
}
