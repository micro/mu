package events

import (
	"strings"
	"testing"
	"time"
)

func TestPublicCalendar(t *testing.T) {
	today := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	days := readBankDays(strings.NewReader(`{
 "england-and-wales":{"events":[{"date":"2027-01-01","title":"New Year’s Day"}]},
 "scotland":{"events":[{"date":"2027-01-01","title":"New Year’s Day"},{"date":"2027-01-04","title":"2nd January"}]},
 "northern-ireland":{"events":[{"date":"2027-01-01","title":"New Year’s Day"}]}
 }`))
	if len(days) != 2 || days[0].Location != "UK" || days[1].Location != "Scotland" {
		t.Fatal(days)
	}
	flights := []External{{Title: "Falcon", Start: today.Add(time.Hour)}, {Title: "Falcon 2", Start: today.Add(2 * time.Hour)}}
	got := publicCalendar(today, days, flights)
	if len(got) != 3 || got[0].Title != "New Year’s Eve" || got[0].Source == "Bank holiday" || got[1].Title != "Falcon" || got[2].Title != "New Year’s Day" || got[2].Source != "Bank holiday" {
		t.Fatal(got)
	}
	got = publicCalendar(today, nil, nil)
	if len(got) != 3 || got[1].Title != "New Year’s Day" || got[2].Title != "World Braille Day" {
		t.Fatal(got)
	}
	got = publicCalendar(today.AddDate(0, 0, 2), days, nil)
	if len(got) == 0 || got[0].Title != "2nd January" {
		t.Fatal(got)
	}
}
