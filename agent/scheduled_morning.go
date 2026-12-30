package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"

	"mu/internal/auth"
	"mu/internal/origin"
	"mu/service/events"
	"mu/service/markets"
	"mu/service/news"
	"mu/service/prayer"
	"mu/service/tasks"
	"mu/service/weather"
)

type briefSource struct {
	Name string `json:"source"`
	Text string `json:"text"`
	URL  string `json:"url,omitempty"`
}

// Fetch a fixed set of read-only sources before the single included model call.
// In particular, a scheduled brief must not depend on someone having opened Home
// recently to warm its in-memory calendar cache.
func morningFacts(ctx context.Context, owner string, schedule *events.Event, now time.Time) (string, string, BriefContent) {
	acc, err := auth.GetAccount(owner)
	if err != nil {
		return "Account unavailable.", "", BriefContent{}
	}
	loc, err := time.LoadLocation(schedule.Zone)
	if err != nil {
		loc = time.UTC
	}
	now = now.In(loc)
	days := 1
	if schedule.Repeat == "weekly" {
		days = 7
	}
	end := time.Date(now.Year(), now.Month(), now.Day()+days, 0, 0, 0, 0, loc)
	var b strings.Builder
	fmt.Fprintf(&b, "Brief date: %s. Name: %s. Saved location: %s.\n", now.Format(time.RFC1123), acc.Name, acc.Place)
	if days == 7 {
		b.WriteString("Prepare a weekly brief looking ahead seven days.\n")
	} else {
		b.WriteString("Prepare today's morning brief.\n")
	}
	if !BriefWorldNews(schedule) {
		b.WriteString("World news is disabled. Omit Headlines.\n")
	}
	if auth.Plan(owner) == "pro" && schedule.Plan {
		b.WriteString("One optional micro-action is explicitly requested. Base it on supplied facts: less than five minutes, one step, a controllable input, and feasible with almost no energy. Omit it if those conditions cannot be met. Keep commitments factual; do not invent free time.\n")
	}

	type lookup struct {
		name string
		read func() briefSource
	}
	jobs := []lookup{{"Calendar", func() briefSource {
		entries := events.ExternalEvents(owner, now, end, 30)
		return briefSource{Name: "Calendar — visible records only; not proof of free time", Text: briefAgenda(events.Upcoming(owner), entries, now, end), URL: origin.Self() + "/events"}
	}}, {"Daily reminder", func() briefSource {
		date := now.Format("2006-01-02")
		return briefSource{Name: "Daily reminder", Text: morningReminder(prayer.DailyReminderForDate(date), date)}
	}}}
	havePlace := strings.TrimSpace(acc.Place) != "" || acc.Lat != 0 || acc.Lon != 0
	if havePlace && (acc.Lat != 0 || acc.Lon != 0) {
		jobs = append(jobs, lookup{"Weather", func() briefSource {
			forecast, err := weather.FetchWeather(ctx, acc.Lat, acc.Lon)
			if err != nil || forecast == nil {
				return briefSource{Name: "Weather"}
			}
			return briefSource{Name: "Weather", Text: briefForecast(forecast, now, acc.Place)}
		}})
	}
	results := make(chan briefSource, len(jobs))
	fetchCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	for _, job := range jobs {
		go func(job lookup) { results <- job.read() }(job)
	}
	sections := map[string]briefSource{}
	for remaining := len(jobs); remaining > 0; remaining-- {
		select {
		case result := <-results:
			sections[result.Name] = result
		case <-fetchCtx.Done():
			remaining = 0
		}
	}
	// Stable ordering despite parallel lookups; missing sources are not invented.
	keys := make([]string, 0, len(sections))
	for k := range sections {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var fallback BriefContent
	reflection := ""
	for _, k := range keys {
		src := sections[k]
		if src.Name == "Daily reminder" {
			reflection = src.Text
			continue
		}
		if k == "Weather" {
			if src.Text != "" {
				fallback.Weather = []BriefItem{{Text: src.Text}}
			}
			continue
		}
		if strings.HasPrefix(k, "Calendar") && !strings.HasPrefix(src.Text, "No calendar entries") {
			for _, line := range strings.Split(src.Text, "\n") {
				fallback.Day = append(fallback.Day, BriefItem{Text: line})
			}
		}
		appendBriefSource(&b, src)
	}
	appendBriefSource(&b, briefSource{Name: "Relevant outstanding work", Text: briefWork(tasks.List(owner, ""), now, end), URL: origin.Self() + "/work"})
	if BriefWorldNews(schedule) {
		stories, items := briefNews(news.GetFeed(), now)
		fallback.Headlines = items
		appendBriefSource(&b, briefSource{Name: "News published in the last 24 hours", Text: stories})
	}
	b.WriteString("\nOnly the sources supplied above are available. Missing calendar entries cannot establish availability. No inbox messages have been evaluated for whether a reply is owed.\n")
	return b.String(), reflection, fallback
}
func briefForecast(forecast *weather.WeatherForecast, now time.Time, place string) string {
	for _, d := range forecast.DailyItems {
		if d.Date.Format("2006-01-02") != now.Format("2006-01-02") {
			continue
		}
		var line string
		if c := forecast.Current; c != nil && strings.TrimSpace(c.Description) != "" && forecast.ObservedAt.In(now.Location()).Format("2006-01-02") == now.Format("2006-01-02") {
			line = fmt.Sprintf("%s and %.0f°C", c.Description, c.TempC)
			if place != "" {
				line += " in " + place
			}
			line += fmt.Sprintf(" this morning. Today’s high is %.0f°C.", d.MaxTempC)
		} else {
			if place != "" {
				line = place + " — "
			}
			if d.Description != "" {
				line += d.Description + ", with a "
			} else {
				line += "A "
			}
			line += fmt.Sprintf("low of %.0f°C and a high of %.0f°C.", d.MinTempC, d.MaxTempC)
		}
		if d.RainChance > 0 {
			line += fmt.Sprintf(" There’s a %d%% chance of rain.", d.RainChance)
		} else if (d.WillRain || d.RainMM > 0) && !strings.Contains(strings.ToLower(d.Description), "rain") {
			line += " Rain is expected."
		}
		return line
	}
	return ""
}

func appendBriefSource(b *strings.Builder, src briefSource) {
	if strings.TrimSpace(src.Text) == "" {
		return
	}
	encoded, _ := json.Marshal(src)
	// Bound encoded bytes, preserving whole source lines (especially news URLs).
	for len(encoded) > 3500 {
		cut := strings.LastIndex(src.Text, "\n")
		if cut < 0 {
			src.Text = "Source omitted because it exceeded the brief size limit."
		} else {
			src.Text = src.Text[:cut]
		}
		encoded, _ = json.Marshal(src)
	}
	b.WriteString("\nSOURCE DATA: " + string(encoded) + "\n")
}
func briefAgenda(local []*events.Event, external []events.External, now, end time.Time) string {
	lines := briefAgendaLines(local, external, now, end, false)
	if len(lines) == 0 {
		return "No calendar entries were returned for this window. This does not establish that the calendar is complete or that the person is free."
	}
	return strings.Join(lines, "\n")
}

// Both daily deliveries use the same calendar source and deduplication.
// For a single day, times alone are sufficient unless an event began earlier.
func briefAgendaLines(local []*events.Event, external []events.External, now, end time.Time, compact bool) []string {
	type item struct {
		at   time.Time
		text string
	}
	label := func(at time.Time, allDay bool) string {
		at = at.In(now.Location())
		if compact && allDay {
			return "All day"
		}
		if allDay {
			return at.Format("Mon 2 Jan") + " (all day)"
		}
		if compact && !at.Before(now) {
			return at.Format("15:04")
		}
		return at.Format("Mon 2 Jan 15:04")
	}
	var rows []item
	for _, e := range local {
		if e == nil {
			continue
		}
		if e.Kind != "" || e.Prompt != "" || e.Paused || e.Fired || !e.When.Before(end) || !e.When.Add(e.Length()).After(now) {
			continue
		}
		rows = append(rows, item{e.When, label(e.When, false) + " — " + e.Title})
	}
	for _, e := range external {
		start, finish := e.Start, e.End
		if e.AllDay {
			// Calendar dates, not midnight instants: a provider may parse
			// DATE values in its own zone. Preserve their calendar day.
			start = time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, now.Location())
			finish = time.Date(finish.Year(), finish.Month(), finish.Day(), 0, 0, 0, 0, now.Location())
		}
		if !start.Before(end) || !finish.After(now) {
			continue
		}
		rows = append(rows, item{start, label(start, e.AllDay) + " — " + e.Title})
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].at.Equal(rows[j].at) {
			return rows[i].text < rows[j].text
		}
		return rows[i].at.Before(rows[j].at)
	})
	var lines []string
	seen := map[string]bool{}
	for _, r := range rows {
		if !seen[r.text] {
			seen[r.text] = true
			lines = append(lines, r.text)
		}
		if len(lines) == 20 {
			break
		}
	}
	return lines
}

func briefWork(items []*tasks.Task, now, end time.Time) string {
	var lines []string
	for _, t := range items {
		if t == nil || !t.Open() {
			continue
		}
		// Avoid repeatedly turning old failed/blocked jobs into a morning alarm.
		due := !t.Due.IsZero() && t.Due.Before(end)
		changed := !t.Updated.Before(now.Add(-24 * time.Hour))
		if !due && !changed {
			continue
		}
		line := fmt.Sprintf("%s [%s] (%s/work?id=%s)", t.Title, t.Status, origin.Self(), url.QueryEscape(t.ID))
		if due {
			line += "; due " + t.Due.In(now.Location()).Format("Mon 2 Jan 15:04")
		}
		if strings.TrimSpace(t.Result) != "" {
			reason := []rune(t.Result)
			if len(reason) > 300 {
				reason = reason[:300]
			}
			line += "; recorded outcome: " + string(reason)
		}
		lines = append(lines, line)
		if len(lines) == 5 {
			break
		}
	}
	return strings.Join(lines, "\n")
}
func briefNews(posts []*news.Post, now time.Time) (string, []BriefItem) {
	var items []BriefItem
	recent := make([]*news.Post, 0, len(posts))
	for _, p := range posts {
		if p == nil || !hasPublicationDate(p.Published) || p.PostedAt.IsZero() || p.PostedAt.Before(now.Add(-24*time.Hour)) || p.PostedAt.After(now) || strings.TrimSpace(p.Title) == "" {
			continue
		}
		u, err := url.Parse(p.URL)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			continue
		}
		recent = append(recent, p)
	}
	sort.SliceStable(recent, func(i, j int) bool { return recent[i].PostedAt.After(recent[j].PostedAt) })
	var lines []string
	seen := map[string]bool{}
	categories := map[string]int{}
	for _, p := range recent {
		if seen[p.URL] || categories[p.Category] >= 3 {
			continue
		}
		seen[p.URL] = true
		categories[p.Category]++
		summary := strings.Join(strings.Fields(p.Description), " ")
		if strings.EqualFold(summary, strings.Join(strings.Fields(p.Title), " ")) {
			summary = ""
		}
		description := []rune(summary)
		if len(description) > 400 {
			description = description[:400]
		}
		line := fmt.Sprintf("Published %s: %s — %s\nSource: %s", p.PostedAt.In(now.Location()).Format(time.RFC3339), p.Title, string(description), p.URL)
		candidate, _ := json.Marshal(strings.Join(append(append([]string{}, lines...), line), "\n"))
		if len(candidate) > 3000 {
			continue
		}
		lines = append(lines, line)
		items = append(items, BriefItem{Title: p.Title, Text: string(description), URL: p.URL})
		if len(lines) == 8 {
			break
		}
	}
	return strings.Join(lines, "\n"), items
}

// PostedAt can be the ingestion time when RSS omitted or malformed its date.
// Such an item must not be passed off as freshly published in a morning brief.
func hasPublicationDate(value string) bool {
	for _, layout := range []string{time.RFC3339Nano, time.RFC1123Z, time.RFC1123, time.RFC822Z, time.RFC822, time.RFC850, time.ANSIC, "2006-01-02T15:04:05-0700", "2006-01-02 15:04:05 -0700"} {
		if _, err := time.Parse(layout, strings.TrimSpace(value)); err == nil {
			return true
		}
	}
	return false
}

// Market rows come directly from observed quotes, never model-written prose.
// Stable ordering and one asset per item keep the section consistent every day.
func briefMarketItems(prices map[string]markets.PriceData, now time.Time) []BriefItem {
	var rows []BriefItem
	for _, symbol := range []string{"BTC", "ETH", "GOLD", "OIL", "GBP", "EUR", "AAPL", "MSFT"} {
		p, ok := prices[symbol]
		if !ok || p.Price <= 0 || p.UpdatedAt.IsZero() || p.UpdatedAt.After(now) {
			continue
		}
		precision := 2
		if symbol == "GBP" || symbol == "EUR" {
			precision = 5
		}
		text := fmt.Sprintf("$%.*f (%+.2f%%)", precision, p.Price, p.Change24h)
		if now.Sub(p.UpdatedAt) > 2*time.Hour {
			text += " — as of " + p.UpdatedAt.UTC().Format("2 Jan, 15:04 MST")
		}
		rows = append(rows, BriefItem{Title: symbol, Text: text, URL: origin.Self() + "/markets"})
	}
	return rows
}

// The verse is the publisher's text, independent of model synthesis.
func morningReminder(d *prayer.ReminderData, date string) string {
	if d == nil || d.Date != date || strings.TrimSpace(d.Verse) == "" {
		return ""
	}
	return "## [Daily verse](" + origin.Self() + "/prayer?date=" + date + ")\n\n> " + strings.ReplaceAll(strings.TrimSpace(d.Verse), "\n", "\n> ")
}

// Keep the facts already fetched for this run if the summary cannot be used.
func resolveMorningBrief(ctx context.Context, content BriefContent, err error, fallback BriefContent, reflection string) (BriefContent, error) {
	if err == nil {
		content.Weather = fallback.Weather
		content.Headlines = groundedBriefHeadlines(content.Headlines, fallback.Headlines)
		if len(content.Day) == 0 {
			content.Day = fallback.Day
		}
		// A usable JSON response is not necessarily a usable briefing.
		// Preserve a substantive model overview; otherwise use the supplied facts.
		overlong := len([]rune(strings.Join(strings.Fields(content.Overview), " "))) > morningOverviewLimit
		if len(strings.Fields(content.Overview)) < 8 || overlong {
			facts := fallback
			facts.Headlines = groundedBriefHeadlines(nil, fallback.Headlines)
			if overview := morningOverview(facts, true); overview != "" || overlong || len(strings.Fields(content.Overview)) < 2 {
				content.Overview = overview
			}
		}
		return content, nil
	}
	if ctx.Err() != nil || (len(fallback.Day)+len(fallback.Weather)+len(fallback.Markets)+len(fallback.Headlines) == 0 && reflection == "") {
		return BriefContent{}, err
	}
	fallback.Headlines = groundedBriefHeadlines(nil, fallback.Headlines)
	fallback.Overview = morningOverview(fallback, true)
	return fallback, nil
}

// Keep editorial judgement, but never trust a model to invent a URL or use
// a title as its entire explanation. The exact source snapshot also provides
// a readable edition when the model produces no usable headlines.
func groundedBriefHeadlines(selected, sources []BriefItem) []BriefItem {
	byURL := make(map[string]BriefItem, len(sources))
	for _, source := range sources {
		if source.URL != "" {
			byURL[source.URL] = source
		}
	}
	var out []BriefItem
	seen := map[string]bool{}
	add := func(item BriefItem) {
		source, ok := byURL[item.URL]
		if !ok || seen[item.URL] || len(out) >= 5 {
			return
		}
		item.Title = strings.TrimSpace(item.Title)
		if item.Title == "" {
			item.Title = source.Title
		}
		item.Text = strings.TrimSpace(item.Text)
		if item.Text == "" || strings.EqualFold(item.Text, item.Title) || strings.EqualFold(item.Text, source.Title) {
			item.Text = strings.TrimSpace(source.Text)
		}
		if item.Text == "" {
			return
		}
		seen[item.URL] = true
		out = append(out, item)
	}
	for _, item := range selected {
		add(item)
	}
	// A completely missing news section should not quietly discard the day's
	// sourced material. Otherwise respect the model's finite editorial selection.
	if len(out) == 0 {
		for _, item := range sources {
			add(item)
		}
	}
	return out
}
