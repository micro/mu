package events

import (
	"testing"
	"time"
)

func TestAgendaWindowAndCopies(t *testing.T) {
	now := time.Date(2026, 12, 31, 11, 0, 0, 0, time.FixedZone("west", -5*3600))
	start := now.Add(time.Hour)
	local := []*Event{nil, {ID: "one", Title: "Lunch", When: start, Minutes: 30}, {Title: "Task", When: start, Prompt: "private"}, {When: start, Kind: "workflow"}, {When: start, Paused: true}, {When: start, Fired: true}}
	midnight := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	external := []External{
		{Title: "Holiday", Start: midnight, End: midnight.AddDate(0, 0, 1), AllDay: true},
		{UID: "one@mu", Title: "Lunch", Start: start, End: start.Add(30 * time.Minute)},
		{Title: "Outside", Start: start.Add(time.Hour)},
		{Title: "Ended", Start: now.Add(-time.Hour), End: now},
	}
	got := Agenda(local, external, now, start.Add(time.Hour))
	if len(got) != 2 || got[0].Title != "Holiday" || got[0].Start.Location() != now.Location() || got[1].LocalID != "one" {
		t.Fatalf("agenda %+v", got)
	}
}
