package exec

import (
	"mu/agent"
	"mu/internal/auth"
	"mu/internal/event"
	"mu/internal/persist"
	"mu/internal/service"
	"mu/service/events"
	"mu/service/tasks"
	"testing"
	"time"
)

func TestWorkReceiptPreventsToolReplay(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	r := request{EventID: "event-1", Account: "owner", Kind: tasks.Kind, ID: "task", Prompt: "do something"}
	calls := 0
	execute := func(request) { calls++ }
	if err := consumeRequest(r, execute); err != nil {
		t.Fatal(err)
	}
	if err := consumeRequest(r, execute); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("executed %d times", calls)
	}
	r.EventID = "event-2"
	if err := persist.Write("work/events/event-2.json", []byte(`"started"`)); err != nil {
		t.Fatal(err)
	}
	if err := consumeRequest(r, execute); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatal("replayed interrupted tool work")
	}
	r.EventID = "event-3"
	if err := consumeRequest(r, execute); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatal("suppressed a new explicit attempt")
	}
}

func TestWorkResolvesOwnedTaskAndRejectsStaleAttempt(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := service.Register(tasks.Spec); err != nil {
		t.Fatal(err)
	}
	task, err := tasks.Create("event-owner", "requested work", "details", tasks.Agent, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if err := tasks.Run("event-owner", task.ID); err != nil {
		t.Fatal(err)
	}
	task, err = tasks.Get("event-owner", task.ID)
	if err != nil {
		t.Fatal(err)
	}
	e := event.Record{ID: "event", Type: event.TaskStarted, Account: "event-owner", Resource: task.ID, Version: task.Attempts[len(task.Attempts)-1].ID}
	r, err := requestFor(e)
	if err != nil || r.Prompt != "requested work\n\ndetails" {
		t.Fatalf("%+v %v", r, err)
	}
	e.Version = "stale"
	r, err = requestFor(e)
	if err != nil || r.Account != "" {
		t.Fatalf("stale attempt accepted: %+v %v", r, err)
	}
	e.Account = "other"
	r, _ = requestFor(e)
	if r.Prompt != "" {
		t.Fatal("cross-account work")
	}
}

func TestBuiltinScheduleWithoutPromptRuns(t *testing.T) {
	const owner = "empty-digest-owner"
	defer events.DeleteAll(owner)
	due := time.Now().Add(-time.Second)
	schedule := &events.Event{ID: "empty-digest", Owner: owner, Kind: "research", Title: "Evening Digest", Sequence: 1, When: due, Advance: events.Advance{Minutes: 15, Recipient: "agent"}}
	if err := events.EditOwned(owner, func(records map[string]*events.Event) error { records[schedule.ID] = schedule; return nil }); err != nil {
		t.Fatal(err)
	}
	for _, typ := range []string{event.ScheduleAdvance, event.ScheduleDue} {
		r, err := requestFor(event.Record{ID: typ + "-empty-digest", Type: typ, Account: owner, Resource: schedule.ID, Version: "1", Data: map[string]interface{}{"when": due, "recipient": "agent"}})
		if err != nil || !r.Builtin || !r.Prepared || r.Prompt != "" {
			t.Fatalf("built-in request lost: %+v %v", r, err)
		}
		calls := 0
		if err := consumeRequest(r, func(request) { calls++ }); err != nil {
			t.Fatal(err)
		}
		if calls != 1 {
			t.Fatal("empty built-in prompt skipped")
		}
	}
	ordinary := request{EventID: "ordinary-empty", Account: owner, Kind: events.Kind}
	if err := consumeRequest(ordinary, func(request) { t.Fatal("ordinary event started agent work") }); err != nil {
		t.Fatal(err)
	}
}

func TestEditorialDispatchUsesSystemReceipt(t *testing.T) {
	for _, tc := range []struct{ id, kind string }{
		{agent.SocialEditorialID, agent.SocialEditorialKind},
		{agent.BlogEditorialID, agent.BlogEditorialKind},
		{agent.ModbotScheduleID, agent.ModbotKind},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			defer events.DeleteAll(auth.MicroID)
			defer events.DeleteAll("foreign-editor")
			due := time.Now().Truncate(time.Hour)
			s := &events.Event{ID: tc.id, Owner: auth.MicroID, Kind: tc.kind, Builtin: true, Sequence: 1, When: due, Repeat: events.RepeatHourly}
			if err := events.EditOwned(auth.MicroID, func(records map[string]*events.Event) error { records[s.ID] = s; return nil }); err != nil {
				t.Fatal(err)
			}
			fact := event.Record{ID: tc.kind + "-test", Type: event.ScheduleDue, Account: auth.MicroID, Resource: tc.id, Version: "1", Data: map[string]interface{}{"when": due}}
			r, err := requestFor(fact)
			if err != nil || !r.Builtin || !r.System || r.Prompt != "" || r.Prepared || !r.Due.Equal(due) {
				t.Fatalf("wrong dispatch: %+v %v", r, err)
			}
			calls := 0
			for i := 0; i < 2; i++ {
				if err := consumeRequest(r, func(request) { calls++ }); err != nil {
					t.Fatal(err)
				}
			}
			if calls != 1 {
				t.Fatal("duplicated system work", calls)
			}
			fact.Version = "0"
			if stale, err := requestFor(fact); err != nil || stale.Account != "" {
				t.Fatalf("stale schedule dispatched: %+v %v", stale, err)
			}
			fact.Version = "1"
			if err := events.EditOwned(auth.MicroID, func(records map[string]*events.Event) error {
				records[tc.id].Paused = true
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			if paused, err := requestFor(fact); err != nil || paused.Account != "" {
				t.Fatalf("paused schedule dispatched: %+v %v", paused, err)
			}
			// Even a forged built-in kind on another account cannot become
			// a privileged job or fall back to a user prompt.
			if err := events.EditOwned("foreign-editor", func(records map[string]*events.Event) error {
				records["fake"] = &events.Event{ID: "fake", Owner: "foreign-editor", Kind: tc.kind, Builtin: true, Sequence: 1, When: due, Prompt: "arbitrary work"}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			fact.Account, fact.Resource = "foreign-editor", "fake"
			if foreign, err := requestFor(fact); err != nil || foreign.Account != "" {
				t.Fatalf("foreign schedule dispatched: %+v %v", foreign, err)
			}
		})
	}
}
