package work

import (
	"mu/internal/auth"
	"mu/service/apps"
	"mu/service/events"
	"mu/service/tasks"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestWorkSeparatesHistory(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "work-history-test"
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true})
	defer auth.RemoveAccountForTest(owner)
	session, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tasks.Create(owner, "Personal reminder", "", tasks.Me, time.Time{}); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"earlier", "later"} {
		if _, err := tasks.RecordOccurrence(owner, "Scheduled "+key, time.Now(), tasks.Occurrence{Key: key, Schedule: "brief", Revision: "1", State: "done"}, "Delivered"); err != nil {
			t.Fatal(err)
		}
	}
	for _, state := range []string{"queued", "failed"} {
		if err := cacheAppBuild(owner, apps.BuildStatusResponse{ID: state, Prompt: "Build " + state, Updated: time.Now(), State: state}); err != nil {
			t.Fatal(err)
		}
	}
	for _, history := range []bool{false, true} {
		path := "/work"
		if history {
			path += "?view=history"
		}
		r := httptest.NewRequest("GET", path, nil)
		r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
		w := httptest.NewRecorder()
		Handler(w, r)
		if w.Code != 200 {
			t.Fatal(w.Code)
		}
		if !history && (!strings.Contains(w.Body.String(), ">To do<") || !strings.Contains(w.Body.String(), "Mark done")) {
			t.Error("personal task cannot be completed from list")
		}
		for title, done := range map[string]bool{"Personal reminder": false, "Build queued": false, "Build failed": true, "Scheduled earlier": true, "Scheduled later": true} {
			if strings.Contains(w.Body.String(), title) != (history == done) {
				t.Errorf("%s misplaced %s", path, title)
			}
		}
	}
}

func TestNewWorkSchedule(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "work-schedule-create"
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true})
	defer auth.RemoveAccountForTest(owner)
	defer events.DeleteAll(owner)
	session, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	post := func(agent string, csrf bool) int {
		values := url.Values{"timing": {"later"}, "title": {"Weekly summary"}, "agent": {agent}, "prompt": {"Summarise the news"}, "when": {time.Now().UTC().Add(24 * time.Hour).Format("2006-01-02T15:04")}, "zone": {"UTC"}, "repeat": {"weekly"}}
		r := httptest.NewRequest("POST", "/work", strings.NewReader(values.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
		if csrf {
			r.Header.Set("X-CSRF-Token", auth.CSRFToken(r))
		}
		w := httptest.NewRecorder()
		Handler(w, r)
		return w.Code
	}
	if post("", false) != 403 || post("me", true) != 400 || len(events.List(owner)) != 0 {
		t.Fatal("unsafe schedule accepted")
	}
	if code := post("", true); code != 303 {
		t.Fatal(code)
	}
	got := events.List(owner)
	if len(got) != 1 || got[0].Repeat != "weekly" || got[0].Prompt != "Summarise the news" {
		t.Fatal(got)
	}
}
