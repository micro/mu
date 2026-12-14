package studio

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"mu/internal/auth"
	"mu/service/apps"
)

func TestStudioUsesPrivateAppBuilder(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "studio-owner"
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true})
	defer auth.RemoveAccountForTest(owner)
	r := httptest.NewRequest("GET", "/studio", nil)
	w := httptest.NewRecorder()
	Handler(w, r)
	if w.Code == http.StatusOK || !strings.Contains(w.Header().Get("Location"), "/login") {
		t.Fatal("Studio must require sign-in")
	}
	sess, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	r = httptest.NewRequest("GET", "/studio", nil)
	r.AddCookie(&http.Cookie{Name: "session", Value: sess.Token})
	w = httptest.NewRecorder()
	Handler(w, r)
	body := w.Body.String()
	if w.Code != http.StatusOK || strings.Contains(body, `href="/apps/new"`) {
		t.Fatal("expected a regular user's Studio page")
	}
	for _, want := range []string{`action="/apps/generate"`, `name="request_key"`, `name="description"`, `href="/agent/new"`, `href="/studio" aria-current="page"`} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(body, `id="builds"`) || !strings.Contains(body, `href="/studio?view=builds"`) {
		t.Fatal("Create should link to history without rendering it")
	}
	r = httptest.NewRequest("GET", "/studio?view=builds", nil)
	r.AddCookie(&http.Cookie{Name: "session", Value: sess.Token})
	w = httptest.NewRecorder()
	Handler(w, r)
	body = w.Body.String()
	if w.Code != http.StatusOK || !strings.Contains(body, `id="builds"`) || strings.Contains(body, `action="/apps/generate"`) || strings.Contains(body, `href="/agent/new"`) {
		t.Fatal("My builds should show history without creation forms")
	}
}

func TestBuildHistory(t *testing.T) {
	body := buildHistory([]apps.BuildStatusResponse{
		{ID: "london", State: "failed", Prompt: "Explore <London>"},
		{ID: "next", State: "generating", Prompt: "New game"},
		{ID: "done", State: "complete", Prompt: "Puzzle"},
	})
	for _, want := range []string{"Explore &lt;London&gt;", "/apps/builds/london", "Failed", "Building", "Ready", "Open app"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
}
