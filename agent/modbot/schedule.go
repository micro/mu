package modbot

import (
	"fmt"
	"time"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/model"
	"mu/service/apps"
	"mu/service/events"
)

const ScheduleKind = "public_moderation"
const ScheduleID = "system-modbot"

func EnsureSchedule(now time.Time) error {
	return events.EditOwned(auth.MicroID, func(records map[string]*events.Event) error {
		if current := records[ScheduleID]; current != nil {
			if current.Kind != ScheduleKind {
				return fmt.Errorf("Modbot schedule identity conflict")
			}
			return nil
		}
		records[ScheduleID] = &events.Event{ID: ScheduleID, Owner: auth.MicroID, Kind: ScheduleKind, Builtin: true, Title: "Modbot public review", Repeat: events.RepeatHourly, When: now.UTC().Truncate(time.Hour).Add(time.Hour), Zone: "UTC", Created: now.UTC(), Sequence: 1}
		return nil
	})
}
func RunSchedule(s *events.Event, revision string, due time.Time) {
	if s == nil || s.Owner != auth.MicroID || s.ID != ScheduleID || s.Kind != ScheduleKind || s.Paused || fmt.Sprint(s.Sequence) != revision || due.IsZero() {
		return
	}
	if err := drain(time.Now(), runner{classify: classify, canAsk: Configured, current: current, hide: hide, approve: apps.ModerationApprove, notify: sendNotice}); err != nil {
		app.Log(ID, "review queue: %v", err)
	}
}
func Status() (bool, string) {
	var next time.Time
	for _, s := range events.List(auth.MicroID) {
		if s.ID == ScheduleID && s.Kind == ScheduleKind && !s.Paused {
			next = s.When
			break
		}
	}
	last, list, err := Snapshot()
	if err != nil {
		return false, "Review queue unavailable"
	}
	pending, manual, hidden := 0, 0, 0
	for _, v := range list {
		switch v.Status {
		case "pending", "reviewing", "decision", "notice":
			pending++
		case "manual", "notice_failed":
			manual++
		case "hidden":
			hidden++
		}
	}
	status := fmt.Sprintf("%d pending · %d need operator · %d hidden", pending, manual, hidden)
	if next.IsZero() {
		return false, "No active hourly schedule · " + status
	}
	status += " · Next check: " + next.UTC().Format("2 Jan 15:04 UTC")
	if !last.IsZero() {
		status += " · Last check: " + last.UTC().Format("2 Jan 15:04 UTC")
	}
	if !model.ModerationEnabled() {
		return pending == 0, "AI review disabled (MODBOT_ENABLED) · " + status
	}
	if !model.Configured() {
		return false, "No model configured · " + status
	}
	return manual == 0 && time.Since(next) < 2*time.Minute, status
}
