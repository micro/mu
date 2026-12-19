package social

import (
	"fmt"
	"time"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/model"
	"mu/service/events"
)

// The system-owned schedule has a stable identity. It uses the same durable
// Events clock and work receipt as the morning brief, not a new polling loop.
const ScheduleKind = "social_editorial"
const ScheduleID = "system-social-editorial"

// EnsureSchedule creates the schedule once; never move the saved due time at
// startup. A previously enrolled schedule still checks its enablement on run.
func EnsureSchedule(now time.Time) error {
	if !model.SocialEnabled() {
		return nil
	}
	return events.EditOwned(auth.MicroID, func(records map[string]*events.Event) error {
		if current := records[ScheduleID]; current != nil {
			if current.Kind != ScheduleKind {
				return fmt.Errorf("editorial schedule identity conflict")
			}
			return nil
		}
		records[ScheduleID] = &events.Event{
			ID: ScheduleID, Owner: auth.MicroID, Kind: ScheduleKind, Builtin: true,
			Title: "Social editorial update", Repeat: events.RepeatHourly,
			When: now.UTC().Truncate(time.Hour).Add(time.Hour),
			Zone: "UTC", Created: now.UTC(), Sequence: 1,
		}
		return nil
	})
}

// RunSchedule is deliberately not a general agent prompt: it can read only
// public caches and publish at most one reviewed update as Micro.
func RunSchedule(schedule *events.Event, revision string, due time.Time) {
	if schedule == nil || schedule.Owner != auth.MicroID || schedule.ID != ScheduleID ||
		schedule.Kind != ScheduleKind || schedule.Paused || fmt.Sprint(schedule.Sequence) != revision || due.IsZero() {
		return
	}
	// An overdue event after downtime may consider new sources once, using
	// the current hour. The durable check prevents a backlog of model calls.
	publishUpdate(time.Now())
}

// Status reads only persisted facts, without running the editor or a model.
func Status() (bool, string) {
	if !model.SocialEnabled() {
		return true, "Disabled (SOCIAL_UPDATES)"
	}
	if !model.Configured() {
		return false, "No model configured"
	}
	if _, err := auth.GetAccount(auth.MicroID); err != nil {
		return false, "Micro account unavailable"
	}
	var next, created time.Time
	for _, schedule := range events.List(auth.MicroID) {
		if schedule.ID == ScheduleID && schedule.Kind == ScheduleKind && !schedule.Paused {
			next, created = schedule.When, schedule.Created
			break
		}
	}
	if next.IsZero() {
		return false, "No active editorial schedule"
	}
	state, err := loadUpdateState()
	if err != nil {
		return false, "Editorial checkpoint unavailable"
	}
	detail := "Next check: " + next.UTC().Format("2 Jan 15:04 UTC")
	if time.Since(next) > 2*time.Minute {
		return false, "Editorial schedule overdue. " + detail
	}
	if state.LastCheck.IsZero() {
		if !created.IsZero() && time.Since(created) > 2*time.Hour {
			return false, "No check recorded since schedule creation. " + detail
		}
		return true, "Awaiting first check. " + detail
	}
	detail += " · Last check: " + state.LastCheck.UTC().Format("2 Jan 15:04 UTC") + " · " + state.Outcome + fmt.Sprintf(" (%d new candidates)", state.Candidates)
	if !state.LastAttempt.IsZero() {
		detail += " · Last model attempt: " + state.LastAttempt.UTC().Format("2 Jan 15:04 UTC")
		if state.AttemptOutcome != "" && state.AttemptOutcome != state.Outcome {
			detail += " (" + state.AttemptOutcome + ")"
		}
	}
	if !state.LastPublished.IsZero() {
		detail += " · Last published: " + state.LastPublished.UTC().Format("2 Jan 15:04 UTC")
	} else {
		detail += " · No recorded publication"
	}
	ok := time.Since(state.LastCheck) < 2*time.Hour &&
		!failedOutcome(state.Outcome) && !failedOutcome(state.AttemptOutcome)
	return ok, detail
}

// Like the shared Home brief, check the durable hourly claim more often than
// inference is allowed. The Events clock is still the primary schedule; this
// recovers a missed or delayed dispatch (including on boot). No new model
// call is made in an already claimed hour, even if both paths run.
func editorialRecoveryLoop() {
	time.Sleep(2 * time.Minute) // let public caches warm, as the brief does
	for {
		if model.SocialEnabled() && model.Configured() {
			recoverEditorial(time.Now())
		}
		time.Sleep(10 * time.Minute)
	}
}

func failedOutcome(outcome string) bool {
	switch outcome {
	case "Attempt reserved", "Model unavailable", "Review unavailable", "Publication failed", "Invalid editorial proposal", "Invalid editorial review", "No valid novel proposal":
		return true
	}
	return false
}

// Re-enrol on a missing schedule (e.g. enablement after startup or a transient
// persistence failure), but never move an existing clock or unpause it.
func recoverEditorial(now time.Time) {
	state, err := loadUpdateState()
	if err != nil || !editorialDue(state, now) {
		return
	}
	if activeEditorialSchedule(now) {
		publishUpdate(now)
	}
}

func activeEditorialSchedule(now time.Time) bool {
	if !model.SocialEnabled() {
		return false
	}
	for _, schedule := range events.List(auth.MicroID) {
		if schedule.ID == ScheduleID {
			return schedule.Kind == ScheduleKind && !schedule.Paused
		}
	}
	if _, err := auth.GetAccount(auth.MicroID); err != nil {
		return false
	}
	if err := EnsureSchedule(now); err != nil {
		app.Log("social", "editorial recovery could not ensure schedule: %v", err)
		return false
	}
	for _, schedule := range events.List(auth.MicroID) {
		if schedule.ID == ScheduleID {
			return schedule.Kind == ScheduleKind && !schedule.Paused
		}
	}
	return false
}

func editorialDue(state updateState, now time.Time) bool {
	hour := now.UTC().Truncate(time.Hour)
	return state.LastCheck.Before(hour) && state.LastAttempt.Before(hour)
}
