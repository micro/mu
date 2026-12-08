package server

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"slices"
	"time"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/data"
	"mu/internal/google"
	"mu/service/events"
)

const calendarReminderLead = 15 * time.Minute

func watchGoogleCalendarReminders() {
	go func() {
		ticker := time.NewTicker(5 * time.Minute)
		defer ticker.Stop()
		for {
			for _, owner := range google.CalendarReminderAccounts() {
				checkGoogleCalendarReminders(owner)
			}
			<-ticker.C
		}
	}()
}

func checkGoogleCalendarReminders(owner string) {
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
	// The receipt must outlive the Inbox conversation so a restart cannot
	// recreate a reminder the recipient already dismissed.
	key := fmt.Sprintf("calendar-reminders/%x.json", sha256.Sum256([]byte(owner)))
	var receipts map[string]time.Time
	if err := data.LoadJSON(key, &receipts); err != nil && !errors.Is(err, os.ErrNotExist) {
		app.Log("events", "could not read Google Calendar reminder receipts for %s: %v", owner, err)
		return
	}
	if receipts == nil {
		receipts = make(map[string]time.Time)
	}
	pruned := false
	for ref, start := range receipts {
		if !start.After(now) {
			delete(receipts, ref)
			pruned = true
		}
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
		if _, ok := receipts[ref]; ok {
			continue
		}
		// Reserve before publishing to Inbox. After an interrupted delivery,
		// replay would be indistinguishable from resurrecting a deletion.
		receipts[ref] = e.Start
		if err := data.SaveJSON(key, receipts); err != nil {
			app.Log("events", "could not reserve Google Calendar reminder for %s: %v", owner, err)
			return
		}
		pruned = false
		when := e.Start.In(zone).Format("Mon 2 Jan, 15:04 MST")
		if err := recordCalendarReminder(owner, ref, "Upcoming: "+e.Title, "Google Calendar · "+when, "/events"); err != nil {
			app.Log("events", "could not record Google Calendar reminder for %s: %v", owner, err)
		}
	}
	if pruned {
		if err := data.SaveJSON(key, receipts); err != nil {
			app.Log("events", "could not prune Google Calendar reminder receipts for %s: %v", owner, err)
		}
	}
}
