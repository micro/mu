package agent

import (
	"context"
	"mu/service/events"
	"mu/service/news"
	"mu/service/tasks"
	"mu/service/weather"
	"strings"
	"testing"
	"time"
)

func TestBriefMissingCalendarDoesNotEstablishAvailability(t *testing.T) {
	now := time.Date(2026, 9, 27, 6, 0, 0, 0, time.UTC)
	text := briefAgenda(nil, nil, now, now.Add(18*time.Hour))
	if !strings.Contains(text, "does not establish") {
		t.Fatal(text)
	}
	text = briefAgenda(nil, []events.External{{Title: "Tomorrow", Start: now.Add(25 * time.Hour), End: now.Add(26 * time.Hour)}, {Title: "Breakfast", Start: now.Add(time.Hour), End: now.Add(2 * time.Hour)}}, now, now.Add(18*time.Hour))
	if strings.Contains(text, "Tomorrow") || !strings.Contains(text, "Breakfast") {
		t.Fatal(text)
	}
}
func TestBriefWorkOmitsOldBlockers(t *testing.T) {
	now := time.Now()
	text := briefWork([]*tasks.Task{{ID: "old", Title: "Old blocked job", Status: "blocked", Updated: now.Add(-72 * time.Hour)}, {ID: "due", Title: "Submit report", Status: "blocked", Due: now.Add(time.Hour), Result: "Needs the invoice"}}, now, now.Add(18*time.Hour))
	if strings.Contains(text, "Old blocked") || !strings.Contains(text, "Submit report") || !strings.Contains(text, "Needs the invoice") || !strings.Contains(text, "/work?id=due") {
		t.Fatal(text)
	}
}
func TestBriefNewsRequiresDatedLinkedRecentSources(t *testing.T) {
	now := time.Now()
	valid := &news.Post{Title: "Recent", Description: "The new service is running after repairs.", URL: "https://example.com/recent", PostedAt: now.Add(-time.Hour), Published: now.Add(-time.Hour).Format(time.RFC3339)}
	text, headlines := briefNews([]*news.Post{valid, valid, {Title: "Old", URL: "https://example.com/old", PostedAt: now.Add(-48 * time.Hour), Published: now.Add(-48 * time.Hour).Format(time.RFC3339)}, {Title: "Undated", URL: "https://example.com/undated", PostedAt: now}}, now)
	if len(headlines) != 1 || headlines[0].Title != valid.Title || headlines[0].Text != valid.Description {
		t.Fatalf("fallback lost context: %+v", headlines)
	}
	if strings.Count(text, valid.URL) != 1 || strings.Contains(text, "Old") || strings.Contains(text, "Undated") {
		t.Fatal(text)
	}
}

func TestMorningBriefProviderWeatherAndRecovery(t *testing.T) {
	now := time.Date(2026, 12, 16, 7, 0, 0, 0, time.UTC)
	days := []weather.DailyItem{{Date: now, Description: "Cloudy", MinTempC: 4, MaxTempC: 9}}
	line := briefForecast(&weather.WeatherForecast{DailyItems: days}, now, "London")
	if line != "London — Cloudy, with a low of 4°C and a high of 9°C." || briefForecast(&weather.WeatherForecast{DailyItems: days}, now.AddDate(0, 0, 1), "London") != "" {
		t.Fatal(line)
	}

	facts := BriefContent{Weather: []BriefItem{{Text: line}}, Day: []BriefItem{{Text: "09:00 Breakfast"}}}
	for _, raw := range []string{`{"overview":"Today.","weather":"Invented"}`, `{"day":`} {
		c, err := parseBriefContent(raw, nil)
		c, err = resolveMorningBrief(context.Background(), c, err, facts, "")
		if err != nil {
			t.Fatal(err)
		}
		got := renderMorningBrief(c, "Asim", &events.Event{Zone: "UTC"}, now, "", false)
		if !strings.Contains(got, "16 December 2026.\n\n"+line) || strings.Contains(got, "Invented") {
			t.Fatal(got)
		}
		if !strings.Contains(got, "## Brief\n\nUpcoming: 09:00 Breakfast.") ||
			!strings.Contains(got, "## Upcoming") || !strings.Contains(got, "Breakfast") {
			t.Fatal("fallback lost the substantive overview", got)
		}
	}
}

func TestMorningBriefReplacesOverlongModelOverview(t *testing.T) {
	facts := BriefContent{Day: []BriefItem{{Text: "09:00 Breakfast"}}}
	content := BriefContent{Overview: strings.Repeat("Long unrelated sentence. ", 20)}
	got, err := resolveMorningBrief(context.Background(), content, nil, facts, "")
	if err != nil || got.Overview != "Upcoming: 09:00 Breakfast." {
		t.Fatalf("got %+v, %v", got, err)
	}
	got, err = resolveMorningBrief(context.Background(), content, nil, BriefContent{}, "")
	if err != nil || got.Overview != "" {
		t.Fatalf("overlong overview without fallback: %+v, %v", got, err)
	}
	content.Overview = "A short, complete summary."
	got, err = resolveMorningBrief(context.Background(), content, nil, BriefContent{}, "")
	if err != nil || got.Overview != content.Overview {
		t.Fatalf("short overview lost: %+v, %v", got, err)
	}
}

func TestMorningForecastReadsNaturally(t *testing.T) {
	now := time.Date(2026, 12, 16, 7, 0, 0, 0, time.UTC)
	f := &weather.WeatherForecast{ObservedAt: now, Current: &weather.CurrentConditions{TempC: 11.9, Description: "Cloudy"}, DailyItems: []weather.DailyItem{{Date: now, Description: "Rain", MaxTempC: 12.7, MinTempC: 3.5, RainChance: 40, RainMM: 1.49}}}
	if got := briefForecast(f, now, "Hampton"); got != "Cloudy and 12°C in Hampton this morning. Today’s high is 13°C. There’s a 40% chance of rain." {
		t.Fatal(got)
	}
}

func TestMorningBriefHeadlinesKeepGroundedContext(t *testing.T) {
	source := BriefItem{Title: "Rail services resume", Text: "The route reopened after overnight repairs.", URL: "https://example.com/rail"}
	fallback := BriefContent{Headlines: []BriefItem{source}}
	for _, selected := range [][]BriefItem{
		nil,
		{{Title: source.Title, URL: source.URL}},
		{{Text: source.Title, URL: source.URL}},
		{{Title: "Unrelated", Text: "Unverified", URL: "https://example.com/fabricated"}},
	} {
		got, err := resolveMorningBrief(context.Background(), BriefContent{Headlines: selected}, nil, fallback, "")
		if err != nil || len(got.Headlines) != 1 || got.Headlines[0] != source {
			t.Fatalf("lost source detail: %+v %v", got.Headlines, err)
		}
	}
	parsed, err := parseBriefContent("{invalid", nil)
	recovered, err := resolveMorningBrief(context.Background(), parsed, err, fallback, "")
	if err != nil || len(recovered.Headlines) != 1 || recovered.Headlines[0] != source {
		t.Fatalf("fallback failed: %+v %v", recovered, err)
	}
	got := groundedBriefHeadlines([]BriefItem{{Title: "Rail services", Text: "Repairs finished overnight; the route is open.", URL: source.URL}}, fallback.Headlines)
	if len(got) != 1 || got[0].Text != "Repairs finished overnight; the route is open." {
		t.Fatalf("editorial judgement lost: %+v", got)
	}
}
