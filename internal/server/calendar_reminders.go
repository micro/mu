package server

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"time"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/google"
	"mu/service/events"
)

const calendarReminderLead = 15 * time.Minute

func watchGoogleCalendarReminders() {
	go func() {
		ticker := time.NewTicker(5 * time.Minute)
		defer ticker.Stop()
		sent := map[string]time.Time{}
		for {
			now := time.Now()
			for ref, start := range sent {
				if !start.After(now) {
					delete(sent, ref)
				}
			}
			for _, owner := range google.CalendarReminderAccounts() {
				checkGoogleCalendarReminders(owner, sent)
			}
			<-ticker.C
		}
	}()
}

func checkGoogleCalendarReminders(owner string, sent map[string]time.Time) {
	acc, err := auth.GetAccount(owner)
	if err != nil || acc.Banned || !google.CalendarReminders(owner) {
		return
	}
	grant := google.ConnectionVersion(owner)
	calendars := google.SelectedCalendars(owner)
	if len(calendars) == 0 {
		return
	}
	now := time.Now()
	end := now.Add(calendarReminderLead)
	upcoming := events.ExternalEvents(owner, now, end, 0)
	// A settings change while reading Google can invalidate every result.
	if !google.CalendarReminders(owner) || grant != google.ConnectionVersion(owner) ||
		!slices.Equal(calendars, google.SelectedCalendars(owner)) {
		return
	}
	zone, err := time.LoadLocation(acc.Zone)
	if err != nil {
		zone = time.UTC
	}
	for _, e := range upcoming {
		if e.AllDay || !e.Start.After(time.Now()) || e.Start.After(end) {
			continue
		}
		identity := e.UID
		if identity == "" {
			identity = e.URL + "\x00" + e.Title
		}
		ref := fmt.Sprintf("google-calendar:%x", sha256.Sum256([]byte(owner+"\x00"+identity+"\x00"+e.Start.UTC().Format(time.RFC3339Nano))))
		if _, ok := sent[ref]; ok {
			continue
		}
		when := e.Start.In(zone).Format("Mon 2 Jan, 15:04 MST")
		if err := recordCalendarReminder(owner, ref, "Upcoming: "+e.Title, "Google Calendar · "+when, "/events"); err != nil {
			app.Log("events", "could not record Google Calendar reminder for %s: %v", owner, err)
			continue
		}
		sent[ref] = e.Start
	}
}
