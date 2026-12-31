package events

import (
	"sort"
	"time"
)

// AgendaEntry is a calendar occurrence. Only a local event has a LocalID.
type AgendaEntry struct {
	LocalID, Title, Location, Source, URL string
	Start, End                            time.Time
	AllDay                                bool
}

// Agenda combines already scoped records without fetching from providers.
// A zero end leaves the window open. Preserve calendar dates across time zones.
func Agenda(local []*Event, external []External, from, to time.Time) []AgendaEntry {
	var entries []AgendaEntry
	var visible []*Event
	overlaps := func(start, end time.Time) bool { return (to.IsZero() || start.Before(to)) && end.After(from) }
	for _, e := range local {
		if e == nil || e.Kind != "" || e.Prompt != "" || e.Paused || e.Fired {
			continue
		}
		end := e.When.Add(e.Length())
		if !overlaps(e.When, end) {
			continue
		}
		visible = append(visible, e)
		entries = append(entries, AgendaEntry{LocalID: e.ID, Title: e.Title, Start: e.When, End: end, Source: "Mu", URL: eventURL(e.ID)})
	}
	date := func(t time.Time) time.Time {
		return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, from.Location())
	}
	for _, x := range withoutLocalCopies(visible, external) {
		start, end := x.Start, x.End
		if start.IsZero() {
			continue
		}
		if !end.After(start) {
			end = start.Add(x.Length())
			if x.AllDay {
				end = start.AddDate(0, 0, 1)
			}
		}
		if x.AllDay {
			start, end = date(start), date(end)
		}
		if !overlaps(start, end) {
			continue
		}
		entries = append(entries, AgendaEntry{Title: x.Title, Start: start, End: end, Location: x.Location, Source: x.Source, AllDay: x.AllDay, URL: externalURL(x)})
	}
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].Start.Equal(entries[j].Start) {
			return entries[i].Title < entries[j].Title
		}
		return entries[i].Start.Before(entries[j].Start)
	})
	return entries
}
