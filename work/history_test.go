package work

import (
	"mu/internal/auth"
	"mu/service/apps"
	"mu/service/tasks"
	"net/http"
	"net/http/httptest"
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
		for title, done := range map[string]bool{"Personal reminder": false, "Build queued": false, "Build failed": true, "Scheduled earlier": true, "Scheduled later": true} {
			if strings.Contains(w.Body.String(), title) != (history == done) {
				t.Errorf("%s misplaced %s", path, title)
			}
		}
	}
}
