package events

import (
	"encoding/json"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

const bankURL = "https://www.gov.uk/bank-holidays"

var bankDays struct {
	sync.RWMutex
	items []External
}

func refreshBankDays() {
	client := http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for {
		delay := time.Hour
		res, err := client.Get(bankURL + ".json")
		if err == nil {
			if res.StatusCode == http.StatusOK {
				if days := readBankDays(res.Body); len(days) > 0 {
					bankDays.Lock()
					bankDays.items = days
					bankDays.Unlock()
					delay = 24 * time.Hour
				}
			}
			res.Body.Close()
		}
		time.Sleep(delay)
	}
}

// Store civil dates as UTC midnight, independent of server timezone.
func readBankDays(r io.Reader) []External {
	var divisions map[string]struct {
		Events []struct{ Title, Date string }
	}
	if json.NewDecoder(io.LimitReader(r, 2<<20)).Decode(&divisions) != nil {
		return nil
	}
	var days []External
	index := map[string]int{}
	for _, region := range []struct{ key, name string }{{"england-and-wales", "England and Wales"}, {"scotland", "Scotland"}, {"northern-ireland", "Northern Ireland"}} {
		for _, e := range divisions[region.key].Events {
			d, err := time.Parse(time.DateOnly, e.Date)
			if err != nil || strings.TrimSpace(e.Title) == "" {
				continue
			}
			key := e.Date + ":" + e.Title
			if i, ok := index[key]; ok {
				days[i].Location += ", " + region.name
				continue
			}
			index[key] = len(days)
			days = append(days, External{Title: e.Title, Start: d, AllDay: true, Location: region.name, Source: "Bank holiday", URL: bankURL + "#" + region.key})
		}
	}
	for i := range days {
		if days[i].Location == "England and Wales, Scotland, Northern Ireland" {
			days[i].Location = "UK"
			days[i].URL = bankURL
		}
	}
	return days
}

// Fixed annual dates from https://www.un.org/observances/list-days-weeks.
// Movable holidays and substitute days come from GOV.UK.
var observances = []struct {
	month time.Month
	day   int
	title string
}{
	{1, 4, "World Braille Day"}, {1, 24, "International Day of Education"},
	{2, 13, "World Radio Day"}, {2, 21, "International Mother Language Day"},
	{3, 8, "International Women’s Day"}, {3, 22, "World Water Day"},
	{4, 7, "World Health Day"}, {4, 22, "International Mother Earth Day"},
	{5, 3, "World Press Freedom Day"}, {5, 20, "World Bee Day"},
	{6, 5, "World Environment Day"}, {6, 20, "World Refugee Day"},
	{7, 11, "World Population Day"}, {7, 30, "International Day of Friendship"},
	{8, 12, "International Youth Day"}, {8, 19, "World Humanitarian Day"},
	{9, 8, "International Literacy Day"}, {9, 21, "International Day of Peace"},
	{10, 16, "World Food Day"}, {10, 24, "United Nations Day"},
	{11, 16, "International Day for Tolerance"}, {11, 20, "World Children’s Day"},
	{12, 10, "Human Rights Day"}, {12, 18, "International Migrants Day"},
}

func publicCalendar(today time.Time, holidays, flights []External) []External {
	var list []External
	end := today.AddDate(0, 0, 31)
	add := func(e External) {
		if !e.Start.Before(today) && e.Start.Before(end) {
			list = append(list, e)
		}
	}
	for _, e := range holidays {
		add(e)
	}
	for year := today.Year(); year <= end.Year(); year++ {
		day := func(m time.Month, d int) time.Time { return time.Date(year, m, d, 0, 0, 0, 0, time.UTC) }
		add(External{Title: "New Year’s Eve", Start: day(12, 31), AllDay: true, Source: "Observance", URL: "https://www.timeanddate.com/holidays/uk/new-year-eve"})
		jan := day(1, 1)
		found := false
		for _, e := range holidays {
			if e.Start.Equal(jan) {
				found = true
				break
			}
		}
		if !found {
			add(External{Title: "New Year’s Day", Start: jan, AllDay: true, Source: "Observance", URL: "https://www.timeanddate.com/holidays/uk/new-year-day"})
		}
		for _, o := range observances {
			add(External{Title: o.title, Start: day(o.month, o.day), AllDay: true, Source: "UN observance", URL: "https://www.un.org/observances/list-days-weeks"})
		}
	}
	if len(flights) > 0 {
		add(flights[0])
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].Start.Before(list[j].Start) })
	return list[:min(3, len(list))]
}

func PublicUpcoming(now time.Time) []External {
	bankDays.RLock()
	days := bankDays.items
	bankDays.RUnlock()
	return publicCalendar(now.UTC().Truncate(24*time.Hour), days, UpcomingLaunches(now))
}
