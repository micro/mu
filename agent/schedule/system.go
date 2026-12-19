// Package schedule describes built-in agent work on the existing Events clock.
// It does not own a scheduler or run model inference.
package schedule

import (
	"fmt"
	"time"

	"mu/service/events"
)

// System identifies one reserved, instance-owned standing instruction. Its
// prompt and allowed effects belong to the registered agent, never an event's
// caller-supplied prompt.
type System struct {
	Owner, ID, Kind, Title string
	Minute                 int // UTC hour offset; stagger expensive jobs on the same clock
}

func (s System) Owns(e *events.Event) bool {
	return e != nil && e.Builtin && e.Owner == s.Owner && e.ID == s.ID && e.Kind == s.Kind
}

// Due admits only an actual occurrence of the same unpaused revision.
func (s System) Due(e *events.Event, revision string, due time.Time) bool {
	return s.Owns(e) && !e.Paused && fmt.Sprint(e.Sequence) == revision && !due.IsZero()
}

// EnsureHourly enrols once, preserving an existing clock, pause and revision
// through startup and configuration changes. Events owns catch-up; agent/exec owns work receipts.
func (s System) EnsureHourly(now time.Time) error {
	if s.Owner == "" || s.ID == "" || s.Kind == "" || s.Title == "" || s.Minute < 0 || s.Minute >= 60 {
		return fmt.Errorf("invalid system schedule")
	}
	return events.EditOwned(s.Owner, func(records map[string]*events.Event) error {
		if e := records[s.ID]; e != nil {
			if !s.Owns(e) {
				return fmt.Errorf("system schedule identity conflict: %s", s.ID)
			}
			return nil
		}
		next := now.UTC().Truncate(time.Hour).Add(time.Duration(s.Minute) * time.Minute)
		if !next.After(now) {
			next = next.Add(time.Hour)
		}
		records[s.ID] = &events.Event{
			ID: s.ID, Owner: s.Owner, Kind: s.Kind, Builtin: true, Title: s.Title,
			Repeat: events.RepeatHourly, When: next, Zone: "UTC", Created: now.UTC(), Sequence: 1,
		}
		return nil
	})
}
