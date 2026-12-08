package server

import (
	"strings"
	"testing"
	"time"

	"mu/internal/auth"
	"mu/internal/google"
	"mu/internal/thread"
	"mu/service/events"
)

func TestGoogleCalendarRemindersOptIn(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner, other = "calendar-reminder-owner", "calendar-reminder-other"
	auth.SetAccountForTest(&auth.Account{ID: owner, Zone: "Europe/London"})
	defer auth.RemoveAccountForTest(owner)
	google.Store(owner, "calendar@example.test", "test-token", []string{google.CalendarScope})
	defer google.Store(owner, "calendar@example.test", "test-token", nil)

	fetch := events.ExternalEntries
	t.Cleanup(func() { events.ExternalEntries = fetch })
	calls := 0
	start := time.Now().Add(10 * time.Minute)
	events.ExternalEntries = func(got string, _, _ time.Time, _ int) []events.External {
		calls++
		if got != owner {
			t.Fatalf("provider read for %q, want %q", got, owner)
		}
		return []events.External{
			{UID: "timed", Title: "Dentist", Start: start},
			{UID: "all-day", Title: "Holiday", Start: start, AllDay: true},
			{UID: "later", Title: "Tomorrow", Start: start.Add(24 * time.Hour)},
		}
	}
	checkGoogleCalendarReminders(owner)
	if calls != 0 {
		t.Fatalf("calendar queried before opt-in")
	}
	if err := google.SetCalendarReminders(owner, true); err != nil {
		t.Fatal(err)
	}
	checkGoogleCalendarReminders(owner)
	checkGoogleCalendarReminders(owner)
	threads := thread.List(owner, 0)
	if len(threads) != 1 || threads[0].Subject != "Upcoming: Dentist" || !thread.Arrived(threads[0]) || !thread.Unread(threads[0]) {
		t.Fatalf("unexpected Inbox reminders: %+v", threads)
	}
	if msgs := thread.Messages(owner, threads[0].ID, 10); len(msgs) != 1 || !strings.Contains(msgs[0].Text, "Google Calendar") {
		t.Fatalf("unexpected reminder messages: %+v", msgs)
	}
	if thread.Get(other, threads[0].ID) != nil {
		t.Fatal("another account can read the reminder")
	}
	thread.Delete(owner, threads[0].ID)
	if err := thread.Flush(); err != nil {
		t.Fatal(err)
	}
	// Each check loads its receipts from disk, with no in-memory deduplication state.
	checkGoogleCalendarReminders(owner)
	if remaining := thread.List(owner, 0); len(remaining) != 0 {
		t.Fatalf("dismissed reminder reappeared: %+v", remaining)
	}

	if err := google.SetCalendarReminders(owner, false); err != nil {
		t.Fatal(err)
	}
	checkGoogleCalendarReminders(owner)
	if calls != 3 {
		t.Fatalf("calendar queried after disabling; %d total queries", calls)
	}
}
