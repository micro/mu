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
	pending, backlog, manual, hidden, resolvedDay := 0, 0, 0, 0, 0
	var oldestPending, oldestBacklog time.Time
	now := time.Now()
	for _, v := range list {
		switch v.Status {
		case "pending", "reviewing", "decision", "notice":
			if v.Historical() {
				backlog++
				if oldestBacklog.IsZero() || v.Created.Before(oldestBacklog) {
					oldestBacklog = v.Created
				}
			} else {
				pending++
				if oldestPending.IsZero() || v.Created.Before(oldestPending) {
					oldestPending = v.Created
				}
			}
		case "manual", "notice_failed":
			manual++
		case "hidden":
			hidden++
		}
		if (v.Status == "cleared" || v.Status == "hidden") && v.Updated.After(now.Add(-24*time.Hour)) {
			resolvedDay++
		}
	}
	status := fmt.Sprintf("%d awaiting review · %d historical backlog · %d need operator · %d hidden", pending, backlog, manual, hidden)
	if !oldestPending.IsZero() {
		status += " · Oldest awaiting review: " + app.TimeAgo(oldestPending)
	}
	if !oldestBacklog.IsZero() {
		status += " · Oldest backlog: " + app.TimeAgo(oldestBacklog)
	}
	status += fmt.Sprintf(" · %d resolved in 24h", resolvedDay)
	if next.IsZero() {
		return false, "No active hourly schedule · " + status
	}
	status += " · Next check: " + next.UTC().Format("2 Jan 15:04 UTC")
	if !last.IsZero() {
		status += " · Last check: " + last.UTC().Format("2 Jan 15:04 UTC")
	}
	if !model.ModerationEnabled() {
		return pending == 0 && backlog == 0 && manual == 0, "AI review disabled (MODBOT_ENABLED) · " + status
	}
	if !model.Configured() {
		return false, "No model configured · " + status
	}
	return manual == 0 && (oldestPending.IsZero() || now.Sub(oldestPending) < 2*time.Hour) && time.Since(next) < 2*time.Minute, status
}
