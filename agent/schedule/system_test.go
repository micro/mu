package schedule

import (
	"testing"
	"time"

	"mu/service/events"
)

func TestEnsurePreservesExistingClockAndPause(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	d := System{Owner: "system-test-owner", ID: "system-test-job", Kind: "system-test-kind", Title: "Test", Minute: 30}
	defer events.DeleteAll(d.Owner)
	now := time.Date(2026, 12, 19, 18, 15, 0, 0, time.UTC)
	if err := d.EnsureHourly(now); err != nil {
		t.Fatal(err)
	}
	e := events.List(d.Owner)[0]
	if !d.Due(e, "1", e.When) || !e.When.Equal(now.Add(15*time.Minute)) || e.Repeat != events.RepeatHourly {
		t.Fatalf("unexpected initial schedule: %+v", e)
	}
	if err := events.EditOwned(d.Owner, func(records map[string]*events.Event) error {
		records[d.ID].Paused = true
		records[d.ID].Sequence = 7
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := d.EnsureHourly(now.Add(3 * time.Hour)); err != nil {
		t.Fatal(err)
	}
	got := events.List(d.Owner)
	if len(got) != 1 || !got[0].When.Equal(e.When) || got[0].Sequence != 7 || !got[0].Paused || d.Due(got[0], "7", e.When) {
		t.Fatalf("restart changed clock or pause: %+v", got)
	}
	// User-authored record with the same name is not the system instruction.
	got[0].Builtin = false
	got[0].Paused = false
	if d.Due(got[0], "7", e.When) {
		t.Fatal("untrusted schedule admitted")
	}
}
