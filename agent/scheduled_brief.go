package agent

import (
	"fmt"
	"github.com/google/uuid"
	"mu/internal/auth"
	"mu/internal/quota"
	"mu/service/events"

	"strings"
	"time"
	_ "time/tzdata"
)

// Brief returns the owner's Home brief schedule, including a paused one.
func Brief(owner string, period ...string) *events.Event {
	wanted := "morning"
	if len(period) > 0 {
		wanted = period[0]
	}
	for _, e := range events.List(owner) {
		if e.Kind == "brief" && BriefPeriod(e) == wanted {
			return e
		}
	}
	return nil
}

// BriefPeriod identifies old schedules without changing their saved identity or time.
func BriefPeriod(e *events.Event) string {
	if e != nil && ((e.Title == "Evening brief" || e.Title == "Evening Debrief") || strings.Contains(e.Prompt, "tomorrow")) {
		return "evening"
	}
	return "morning"
}

// ScheduleBrief updates one standing instruction atomically, without creating
// calendar invitations. Repeated form submissions cannot duplicate the job.
func ScheduleBrief(owner, clock, zone, repeat, period string, paused bool) error {
	return scheduleBrief(owner, clock, zone, repeat, period, paused, false)
}

func scheduleBrief(owner, clock, zone, repeat, period string, paused, builtin bool, news ...bool) error {
	if owner == "" {
		return fmt.Errorf("sign in to schedule a brief")
	}
	if !paused && !briefEntitled(owner) {
		return fmt.Errorf("choose a paid plan at /pricing to enable your Morning Update")
	}
	loc, err := time.LoadLocation(zone)
	if err != nil || zone == "" || zone == "Local" {
		return fmt.Errorf("choose a valid timezone")
	}
	t, err := time.Parse("15:04", clock)
	if err != nil {
		return fmt.Errorf("choose a valid time")
	}
	if repeat != "daily" && repeat != "weekdays" && repeat != "weekly" {
		return fmt.Errorf("choose daily, weekdays or weekly")
	}
	repeat = BriefFrequency(owner, repeat)
	if period != "morning" {
		return fmt.Errorf("only the Morning Update is available")
	}
	prompt := "Give me a morning brief: what happened overnight and what is relevant for today."
	now := time.Now().In(loc)
	next := time.Date(now.Year(), now.Month(), now.Day(), t.Hour(), t.Minute(), 0, 0, loc)
	for !next.After(now) || (repeat == "weekdays" && (next.Weekday() == time.Saturday || next.Weekday() == time.Sunday)) {
		next = next.AddDate(0, 0, 1)
	}
	return events.EditOwned(owner, func(records map[string]*events.Event) error {
		var old *events.Event
		for _, e := range records {
			if e.Owner == owner && e.Kind == "brief" && BriefPeriod(e) == period {
				old = e
				break
			}
		}
		if builtin && old != nil && !legacyBrief(old) {
			return nil
		}
		e := &events.Event{ID: uuid.New().String(), Owner: owner, Created: time.Now().UTC()}
		if old != nil {
			*e = *old
		}
		e.Kind, e.Title, e.When, e.Zone, e.Repeat, e.Prompt, e.Paused = "brief", "Morning Update", next, zone, repeat, prompt, paused
		// An explicit change of delivery time requests a new occurrence, even
		// when the previous brief was delivered earlier today. Preference-only
		// saves and automatic enrollment must retain the cadence guard.
		if old != nil && !builtin && !paused {
			oldClock := old.When.In(loc).Format("15:04")
			if oldClock != clock || old.Zone != zone || old.Repeat != repeat {
				e.LastBrief = time.Time{}
			}
		}
		e.Fired, e.FiredAt = false, time.Time{}
		e.Builtin = builtin
		if builtin && old != nil {
			e.Paused = old.Paused
		}
		if len(news) > 0 {
			value := news[0]
			e.WorldNews = &value
		}
		e.Advance = scheduledAdvance(e.Kind)
		e.Sequence++
		records[e.ID] = e
		return nil
	})
}

// Retired evening schedules are never shown or executed. Keep recognition of
// legacy records so old persisted schedules cannot resume after a restart.
func retiredBrief(e *events.Event) bool {
	return e != nil && e.Kind == "brief" && BriefPeriod(e) == "evening"
}

// The first shipped brief default was a tomorrow brief at 20:00. Migrate that
// exact legacy preset once; renamed schedules and other times stay untouched.
func legacyBrief(e *events.Event) bool {
	if e == nil || e.Kind != "brief" || e.Title != "Daily brief" || e.Prompt != "Give me a brief for tomorrow" || e.Repeat != "daily" {
		return false
	}
	loc, err := time.LoadLocation(e.Zone)
	if err != nil {
		return false
	}
	at := e.When.In(loc)
	return at.Hour() == 20 && at.Minute() == 0
}

// BriefWorldNews preserves the existing inclusion for schedules made before this preference.
func BriefWorldNews(e *events.Event) bool { return e == nil || e.WorldNews == nil || *e.WorldNews }

// ConfigureBrief changes one owned schedule atomically. Toggles preserve its identity and cadence.
func ConfigureBrief(owner string, enabled, news bool, zone string, periods ...string) error {
	if enabled && !briefEntitled(owner) {
		return fmt.Errorf("choose a paid plan at /pricing to enable your Morning Update")
	}
	period := "morning"
	if len(periods) > 0 {
		period = periods[0]
	}
	if period != "morning" {
		return fmt.Errorf("only the Morning Update is available")
	}
	if owner == "" {
		return fmt.Errorf("sign in to change your brief")
	}
	return events.EditOwned(owner, func(records map[string]*events.Event) error {
		var old *events.Event
		for _, e := range records {
			if e.Owner == owner && e.Kind == "brief" && BriefPeriod(e) == period {
				old = e
				break
			}
		}
		var e events.Event
		if old != nil {
			e = *old
		} else {
			loc, err := time.LoadLocation(zone)
			if err != nil || zone == "" || zone == "Local" {
				return fmt.Errorf("a valid timezone is needed for your Morning Update")
			}
			now := time.Now().In(loc)
			e = events.Event{ID: uuid.NewString(), Owner: owner, Kind: "brief", Builtin: true, Title: "Morning Update", Zone: zone, Repeat: "daily", Prompt: "Give me a brief for today", Created: time.Now().UTC(), When: time.Date(now.Year(), now.Month(), now.Day(), 6, 0, 0, 0, loc)}
		}
		e.Builtin = false // An explicit preference, not automatic enrollment.
		e.Paused = !enabled
		e.Repeat = BriefFrequency(owner, e.Repeat)
		e.WorldNews = &news
		e.Advance = scheduledAdvance(e.Kind)
		e.Sequence++
		if enabled && !e.When.After(time.Now()) {
			at := e.When
			if loc, err := time.LoadLocation(e.Zone); err == nil {
				at = at.In(loc)
			}
			next, ok := events.NextTime(at, e.Repeat, time.Now())
			if !ok {
				return fmt.Errorf("invalid brief schedule")
			}
			e.When = next
		}
		e.Fired = false
		e.FiredAt = time.Time{}
		records[e.ID] = &e
		return nil
	})
}

// Retain saved cadence; entitlement is checked separately before generation.
func BriefFrequency(owner, requested string) string { return requested }

func briefEntitled(owner string) bool { return !quota.Charging() || auth.Plan(owner) != "free" }
