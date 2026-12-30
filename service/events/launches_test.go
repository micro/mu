package events

import (
	"strings"
	"testing"
	"time"
)

func TestLaunchWindow(t *testing.T) {
	items, err := readLaunches(strings.NewReader(`{"results":[{"name":"Launch","slug":"launch","net":"2030-01-02T00:00:00Z"},{"name":"No estimate"}]}`))
	if err != nil || len(items) != 1 {
		t.Fatal(items, err)
	}
	now := items[0].Start.Add(-time.Minute)
	launches.Lock()
	old, at := launches.items, launches.fetched
	launches.items, launches.fetched = items, now
	launches.Unlock()
	defer func() { launches.Lock(); launches.items, launches.fetched = old, at; launches.Unlock() }()
	if len(UpcomingLaunches(now)) != 1 || len(UpcomingLaunches(now.Add(time.Minute))) != 0 {
		t.Fatal("wrong launch window")
	}
}
