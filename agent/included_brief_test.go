package agent

import (
	"strings"
	"testing"
)

func TestBriefFactsIncludeMarketQuotes(t *testing.T) {
	quote := BriefItem{Title: "BTC", Text: "$77775.94 (+1.79%)"}
	got := briefFactsWithMarkets("Calendar facts", []BriefItem{quote})
	if !strings.Contains(got, "Calendar facts") || !strings.Contains(got, "Market quotes") || !strings.Contains(got, quote.Title+": "+quote.Text) {
		t.Fatal(got)
	}
	if got := briefFactsWithMarkets("Calendar facts", nil); got != "Calendar facts" {
		t.Fatal(got)
	}
}

func TestBriefStructuredResponse(t *testing.T) {
	for _, bad := range []string{"Good morning!", "null", "{}", `{"day":"a paragraph"}`, `{"day":[]} trailing`} {
		if _, err := parseBriefContent(bad, nil); err == nil {
			t.Fatalf("accepted invalid response %s", bad)
		}
	}
	result, err := parseBriefContent(`{"day":[{"text":"Meeting at 9am","url":"https://micro.mu/events"}],"weather":[],"prayer":[],"headlines":[],"priorities":[]}`, nil)
	if err != nil || len(result.Day) != 1 {
		t.Fatal(result, err)
	}
}

func TestBriefUsesApplicationMarketsBeforeValidation(t *testing.T) {
	quote := BriefItem{Title: "BTC", Text: "$77775.94 (+1.79%)"}
	for _, raw := range []string{
		`{"day":[],"travel":[],"weather":[],"prayer":[],"headlines":[],"markets":[],"priorities":[]}`,
		`{"markets":[{"text":"Invented model prices"}]}`,
	} {
		result, err := parseBriefContent(raw, []BriefItem{quote})
		if err != nil || len(result.Markets) != 1 || result.Markets[0] != quote {
			t.Fatalf("application markets not used: %+v, %v", result, err)
		}
	}
	for _, raw := range []string{"null", "not JSON", `{"day":"invalid"}`} {
		if _, err := parseBriefContent(raw, []BriefItem{quote}); err == nil {
			t.Fatalf("accepted malformed response with market fallback: %s", raw)
		}
	}
	if _, err := parseBriefContent(`{"markets":[{"text":"Invented model prices"}]}`, nil); err == nil {
		t.Fatal("model market prices counted as usable content")
	}
}

func TestBriefIgnoresRetiredSections(t *testing.T) {
	if _, err := parseBriefContent(`{"travel":[{"text":"Train"}],"prayer":[{"text":"Time"}]}`, nil); err == nil {
		t.Fatal("retired sections counted as useful content")
	}
}
