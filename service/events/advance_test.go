package events

import (
	"encoding/json"
	"fmt"
	"mu/internal/data"
	"mu/internal/event"
	"mu/internal/persist"
	"testing"
	"time"
)

func TestAdvancePreservesDeliveryAndRecurs(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	mu.Lock()
	previous := events
	events = map[string]*Event{}
	mu.Unlock()
	defer func() { mu.Lock(); events = previous; mu.Unlock() }()
	due := time.Now().UTC().Add(time.Hour)
	e, err := CreateScheduled("advance-owner", "Brief", due, "", 0, "daily", "Read news", Advance{Minutes: 10, Recipient: "agent"}, "UTC")
	if err != nil {
		t.Fatal(err)
	}
	ordinary, err := Create("advance-owner", "Meeting", due, "")
	if err != nil {
		t.Fatal(err)
	}
	fireDueAt(due.Add(-11 * time.Minute))
	if !events[e.ID].AdvanceFor.IsZero() {
		t.Fatal("advanced too soon")
	}
	fireDueAt(due.Add(-10 * time.Minute))
	if !events[e.ID].AdvanceFor.Equal(due) || !events[e.ID].When.Equal(due) || events[e.ID].Fired {
		t.Fatal("preparation changed delivery")
	}
	if !events[ordinary.ID].AdvanceFor.IsZero() {
		t.Fatal("ordinary event prepared")
	}
	fireDueAt(due)
	next := due.AddDate(0, 0, 1)
	if !events[e.ID].When.Equal(next) {
		t.Fatal("recurrence lost")
	}
	fireDueAt(next.Add(-10 * time.Minute))
	if !events[e.ID].AdvanceFor.Equal(next) {
		t.Fatal("next occurrence not prepared")
	}
}

func TestAdvanceValidation(t *testing.T) {
	for _, a := range []Advance{{Minutes: -1, Recipient: "agent"}, {Minutes: 10, Recipient: "other"}, {Minutes: 10081, Recipient: "user"}} {
		if validAdvance(a, "Read news") == nil {
			t.Fatalf("accepted %+v", a)
		}
	}
	if validAdvance(Advance{Minutes: 10, Recipient: "agent"}, "") == nil {
		t.Fatal("agent trigger without instructions")
	}
}

func TestHourlyScheduleRestoredAfterOutageFiresOnlyOnce(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	mu.Lock()
	previous := events
	events = map[string]*Event{}
	mu.Unlock()
	defer func() { mu.Lock(); events = previous; mu.Unlock() }()
	due := time.Date(2030, 1, 1, 10, 0, 0, 0, time.UTC)
	e, err := CreateStanding("system-owner", "Check public updates", due, "", 0, RepeatHourly, "", "UTC")
	if err != nil {
		t.Fatal(err)
	}
	// Rebuild in-memory state from the durable schedule file as boot does.
	var restored []*Event
	if err := data.LoadJSON(storeKey, &restored); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	events = map[string]*Event{}
	for _, record := range restored {
		events[record.ID] = record
	}
	mu.Unlock()
	now := due.Add(3*time.Hour + 20*time.Minute)
	fireDueAt(now)
	fireDueAt(now.Add(time.Second))
	if !events[e.ID].When.Equal(due.Add(4 * time.Hour)) {
		t.Fatal("hourly clock drifted")
	}
	b, err := persist.Read("outbox/head.json")
	if err != nil {
		t.Fatal(err)
	}
	var head int
	if err = json.Unmarshal(b, &head); err != nil {
		t.Fatal(err)
	}
	// CreateStanding can emit an events.changed record before the due record,
	// so verify the number of due facts rather than assume the head starts at 0.
	dueFacts := 0
	for i := 1; i <= head; i++ {
		b, err := persist.Read(fmt.Sprintf("outbox/log/%020d.json", i))
		if err != nil {
			t.Fatal(err)
		}
		var rec event.Record
		if err = json.Unmarshal(b, &rec); err != nil {
			t.Fatal(err)
		}
		if rec.Type == event.ScheduleDue && rec.Resource == e.ID {
			dueFacts++
		}
	}
	if dueFacts != 1 {
		t.Fatalf("missed hours replayed: %d due facts", dueFacts)
	}
}
