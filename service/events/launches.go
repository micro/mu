package events

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"sync"
	"time"
)

// A shared calendar, separate from account schedules and reminder delivery.
var launches struct {
	sync.RWMutex
	items   []External
	fetched time.Time
}

func UpcomingLaunches(now time.Time) []External {
	launches.RLock()
	defer launches.RUnlock()
	if now.Sub(launches.fetched) > 2*time.Hour {
		return nil
	}
	var out []External
	for _, e := range launches.items {
		if e.Start.After(now) {
			out = append(out, e)
		}
		if len(out) == 3 {
			break
		}
	}
	return out
}

func readLaunches(r io.Reader) ([]External, error) {
	var feed struct {
		Results []struct {
			Name, Slug string
			Net        time.Time
		}
	}
	if err := json.NewDecoder(io.LimitReader(r, 1<<20)).Decode(&feed); err != nil {
		return nil, err
	}
	var items []External
	for _, l := range feed.Results {
		if l.Name == "" || l.Slug == "" || l.Net.IsZero() {
			continue
		}
		items = append(items, External{Title: l.Name, Start: l.Net.UTC(), URL: "https://spacelaunchnow.me/launch/" + url.PathEscape(l.Slug) + "/", Source: "The Space Devs"})
	}
	return items, nil
}

func refreshLaunches() {
	client := http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for {
		res, err := client.Get("https://ll.thespacedevs.com/2.3.0/launches/upcoming/?format=json&limit=10&ordering=net")
		if err == nil {
			if res.StatusCode == 200 {
				if list, err := readLaunches(res.Body); err == nil {
					launches.Lock()
					launches.items, launches.fetched = list, time.Now()
					launches.Unlock()
				}
			}
			res.Body.Close()
		}
		time.Sleep(30 * time.Minute)
	}
}
