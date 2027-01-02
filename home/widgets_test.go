package home

import (
	"encoding/json"
	"fmt"
	"io"
	"mu/internal/auth"
	"mu/service/events"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestHomeWidgetsRefreshColdCalendar(t *testing.T) {
	owner := "home-calendar-cold"
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true})
	defer auth.RemoveAccountForTest(owner)
	session, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	oldEntries, oldConnected := events.ExternalEntries, events.ExternalConnected
	defer func() { events.ExternalEntries, events.ExternalConnected = oldEntries, oldConnected }()
	calls := 0
	events.ExternalConnected = func(id string) bool { return id == owner }
	events.ExternalEntries = func(id string, from, to time.Time, limit int) []events.External {
		if id != owner {
			t.Fatalf("wrong calendar owner %q", id)
		}
		calls++
		return []events.External{{Title: "School pickup", Start: time.Now().Add(time.Hour)}}
	}
	if !strings.Contains(homeWidgets(owner), `data-refresh="true"`) {
		t.Fatal("cold calendar not marked for refresh")
	}
	for i := 0; i < 2; i++ {
		r := httptest.NewRequest("GET", "/home?view=widgets", nil)
		r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
		w := httptest.NewRecorder()
		Handler(w, r)
		if w.Code != 200 || !strings.Contains(w.Body.String(), "School pickup") {
			t.Fatalf("missing calendar: %s", w.Body.String())
		}
	}
	if calls != 1 {
		t.Fatalf("provider called %d times, want cache reuse", calls)
	}
	w := httptest.NewRecorder()
	Handler(w, httptest.NewRequest("GET", "/home?view=widgets", nil))
	if w.Code != 303 {
		t.Fatal("widgets accessible without session")
	}
}

func TestEmptyHomeCalendarOffersConnectionOnlyWhenAvailable(t *testing.T) {
	const owner = "home-calendar-connection"
	old := events.ExternalConnected
	t.Cleanup(func() { events.ExternalConnected = old })
	events.ExternalConnected = nil
	if strings.Contains(homeWidgets(owner), "Connect Google Calendar") {
		t.Fatal("offered Google connection without a provider")
	}
	events.ExternalConnected = func(string) bool { return false }
	if !strings.Contains(homeWidgets(owner), "Connect Google Calendar") {
		t.Fatal("missing Google Calendar setup link")
	}
	events.ExternalConnected = func(string) bool { return true }
	if strings.Contains(homeWidgets(owner), "Connect Google Calendar") {
		t.Fatal("offered Google connection to a connected account")
	}
}

type forecastTransport struct{ calls int }

func (f *forecastTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	f.calls++
	if r.URL.Query().Get("latitude") != "51.738000" || r.URL.Query().Get("longitude") != "-0.412000" {
		return nil, fmt.Errorf("unexpected forecast location")
	}
	body := `{"timezone":"UTC","current":{"temperature_2m":13.8,"weather_code":0},"daily":{"time":["2027-01-02"]}}`
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
}

func TestHomeWeatherAfterPaint(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GOOGLE_API_KEY", "")
	const owner = "home-weather-cold"
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true, Place: "A & B", Lat: 51.738, Lon: -0.412})
	defer auth.RemoveAccountForTest(owner)
	session, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	transport := &forecastTransport{}
	old := http.DefaultTransport
	http.DefaultTransport = transport
	defer func() { http.DefaultTransport = old }()
	const path = "/home?view=widgets&refresh=weather&lat=1&lon=2"
	get := func(path string) string {
		r := httptest.NewRequest("GET", path, nil)
		r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
		w := httptest.NewRecorder()
		Handler(w, r)
		if w.Code != 200 || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
			t.Fatalf("unexpected response %d %v", w.Code, w.Header())
		}
		return w.Body.String()
	}
	if !strings.Contains(get("/home"), "data-weather-pending") || transport.calls != 0 {
		t.Fatal("cold Home must defer forecast")
	}
	for i := 0; i < 2; i++ {
		var data struct{ Weather string }
		if err := json.Unmarshal([]byte(get(path)), &data); err != nil || !strings.Contains(data.Weather, "A &amp; B · 14°C") {
			t.Fatalf("forecast %q, err %v", data.Weather, err)
		}
	}
	if got := get("/home"); strings.Contains(got, "data-weather-pending") || !strings.Contains(got, "14°C") || transport.calls != 1 {
		t.Fatalf("expected cached conditions, calls %d", transport.calls)
	}
	w := httptest.NewRecorder()
	Handler(w, httptest.NewRequest("GET", path, nil))
	if w.Code != 303 {
		t.Fatal("forecast available without session")
	}
}
