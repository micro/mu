package home

import (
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
