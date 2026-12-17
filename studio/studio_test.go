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
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `href="/pricing"`) || !strings.Contains(w.Body.String(), `href="/signup?redirect=%2Fstudio"`) || strings.Contains(w.Body.String(), "request_key") {
		t.Fatal("expected public Studio introduction without private builder")
	}
	if !strings.Contains(w.Body.String(), `id="guest-studio-title">Create and publish apps.</h1>`) || strings.Contains(w.Body.String(), "<blockquote>") {
		t.Fatal("public Studio should introduce the product before the cards")
	}
	for _, path := range []string{"/studio?view=apps", "/studio?view=builds", "/studio?retry=private"} {
		r = httptest.NewRequest("GET", path, nil)
		w = httptest.NewRecorder()
		Handler(w, r)
		if w.Code == http.StatusOK || !strings.Contains(w.Header().Get("Location"), "/login") {
			t.Fatal("private Studio views must require sign-in")
		}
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
	if strings.Count(body, `class="list-row"`) != 3 {
		t.Fatal("expected one row per build")
	}
	for _, want := range []string{"Explore &lt;London&gt;", "/apps/builds/london", "Failed", "Building", "Ready", "Open app"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
}

func TestMyApps(t *testing.T) {
	body := myApps([]apps.SavedApp{{Slug: "game", Name: "A <game>"}})
	for _, want := range []string{"A &lt;game&gt;", "/apps/game/edit", "/apps/game/versions", "/apps/game/share"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %s", want)
		}
	}
	if !strings.Contains(myApps(nil), `href="/studio"`) {
		t.Fatal("empty list should offer creation")
	}
}

func TestShowcaseCard(t *testing.T) {
	body := showcaseCard("xyz-showcase", []apps.StudioTile{{Name: "<Game>", Slug: "game", IconSlug: "build-one"}})
	for _, want := range []string{"See what others have built", `href="/apps/xyz-showcase"`, `href="/apps/game"`, `src="/apps/build-one/icon.svg"`, "&lt;Game&gt;"} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing %s in %s", want, body)
		}
	}
}

func TestRequestsBoard(t *testing.T) {
	if body := requestsBoard("xyz-requests"); !strings.Contains(body, `src="/apps/xyz-requests?widget=1"`) || !strings.Contains(body, "no payments") {
		t.Fatal(body)
	}
	if body := requestsBoard(""); strings.Contains(body, "<iframe") || !strings.Contains(body, "/apps/-/catalog") {
		t.Fatal(body)
	}
}
