package modbot

import (
	"fmt"
	"time"

	"mu/agent/schedule"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/model"
	"mu/service/apps"
	"mu/service/events"
)

const ScheduleKind = "public_moderation"
const ScheduleID = "system-modbot"

func Definition() schedule.System {
	return schedule.System{Owner: auth.MicroID, ID: ScheduleID, Kind: ScheduleKind, Title: "Modbot public review"}
}

func EnsureSchedule(now time.Time) error {
	return Definition().EnsureHourly(now)
}

func RunSchedule(s *events.Event, revision string, due time.Time) {
	if !Definition().Due(s, revision, due) {
		return
	}
	if err := drain(time.Now(), runner{classify: classify, canAsk: Configured, current: current, hide: hide, approve: apps.ModerationApprove, notify: sendNotice}); err != nil {
		app.Log(ID, "review queue: %v", err)
	}
}
func Status() (bool, string) {
	var next time.Time
	for _, s := range events.List(auth.MicroID) {
		if Definition().Owns(s) && !s.Paused {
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
