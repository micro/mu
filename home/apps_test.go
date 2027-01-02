package home

import (
	"mu/internal/auth"
	"mu/internal/service"
	"mu/internal/thread"
	"mu/service/apps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
)

func TestSavedAppContinuesOwnedConversation(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "saved-app-owner"
	auth.SetAccountForTest(&auth.Account{ID: owner, Name: "App Owner", Approved: true, Admin: true})
	defer auth.RemoveAccountForTest(owner)
	sess, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.Register(apps.Spec); err != nil {
		t.Fatal(err)
	}
	origin := thread.Open(owner, thread.WebClient, "original-app-conversation")
	a, err := apps.CreateApp(owner, "A useful packing checklist for a long journey", "saved-app-test", "A reusable checklist with your own saved entries.", "", "<p>Checklist</p>", "", 0, false, origin.ID)
	if err != nil {
		t.Fatal(err)
	}
	request := func(method, slug string, csrf bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/home/apps", strings.NewReader(url.Values{"slug": {slug}}.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.AddCookie(&http.Cookie{Name: "session", Value: sess.Token})
		if csrf {
			r.Header.Set("X-CSRF-Token", auth.CSRFToken(r))
		}
		w := httptest.NewRecorder()
		AppsHandler(w, r)
		return w
	}
	if got := request("POST", a.Slug, false).Code; got != 403 {
		t.Fatalf("csrf: %d", got)
	}
	if got := request("POST", "not-owned", true).Code; got != 404 {
		t.Fatalf("foreign app: %d", got)
	}
	for i := 0; i < 2; i++ {
		w := request("POST", a.Slug, true)
		if w.Code != 303 || w.Header().Get("Location") != "/agent/micro?session="+origin.ID {
			t.Fatalf("continuation: %d %s", w.Code, w.Header().Get("Location"))
		}
	}
	if len(thread.Messages(owner, origin.ID, 0)) != 1 {
		t.Fatal("duplicate context")
	}
	w := request("GET", "", false)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Continue with Micro") || !strings.Contains(w.Body.String(), "/apps/"+a.Slug+"/icon.svg") || !strings.Contains(w.Body.String(), `href="/studio?view=new-app"`) || strings.Contains(w.Body.String(), "Install apps") {
		t.Fatal("collection missing")
	}
	canonical := httptest.NewRequest("GET", "/apps?view=mine", nil)
	canonical.AddCookie(&http.Cookie{Name: "session", Value: sess.Token})
	canonicalView := httptest.NewRecorder()
	apps.Handler(canonicalView, canonical)
	if canonicalView.Code != 200 || !strings.Contains(canonicalView.Body.String(), `href="/apps?view=mine" aria-current="page"`) || !strings.Contains(canonicalView.Body.String(), a.Slug+"/icon.svg") {
		t.Fatal("Apps does not own its personal collection", canonicalView.Code)
	}
	if dir := os.Getenv("MU_UI_FIXTURES"); dir != "" {
		if err := os.WriteFile(dir+"/apps.html", w.Body.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
	}
	// A legacy app without provenance gets one stable conversation, never a fresh
	// conversation on every return.
	legacy, err := apps.CreateApp(owner, "Legacy tool", "legacy-app-test", "", "", "<p>Legacy</p>", "", 0, false)
	if err != nil {
		t.Fatal(err)
	}
	first := request("POST", legacy.Slug, true)
	second := request("POST", legacy.Slug, true)
	if first.Code != 303 || first.Header().Get("Location") != second.Header().Get("Location") {
		t.Fatal("legacy conversation not stable")
	}
}

func TestHomeAppAndLibraryViews(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "home-view-owner"
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true})
	defer auth.RemoveAccountForTest(owner)
	sess, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	for _, view := range []string{"apps", "library"} {
		r := httptest.NewRequest("GET", "/home?view="+view, nil)
		r.AddCookie(&http.Cookie{Name: "session", Value: sess.Token})
		w := httptest.NewRecorder()
		Handler(w, r)
		body := w.Body.String()
		if w.Code != 200 || !strings.Contains(body, `href="/home?view=`+view+`" aria-current="page"`) || strings.Contains(body, `aria-label="App views"`) {
			t.Fatalf("wrong Home navigation for %s: %d", view, w.Code)
		}
		if view == "apps" && (!strings.Contains(body, "data-apps-only") || !strings.Contains(body, `href="/apps"`) || !strings.Contains(body, `href="/apps?view=mine"`)) {
			t.Fatal("missing personal launcher or discovery links")
		}
	}
}

func TestHomeAppDiscovery(t *testing.T) {
	t.Setenv("MU_PUBLIC_HOME", "full")
	t.Setenv("HOME", t.TempDir())
	const owner = "discovery-owner"
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true})
	defer auth.RemoveAccountForTest(owner)
	for _, slug := range []string{"discover-public", "discover-private"} {
		if _, err := apps.CreateApp(owner, slug, slug, "", "", "<p>Test</p>", "", 0, slug == "discover-public"); err != nil {
			t.Fatal(err)
		}
		defer apps.DeleteApp(slug)
	}
	for _, tc := range []struct {
		path, query string
		found       bool
	}{
		{"/?view=apps", "", true},
		{"/?view=apps&pricing=paid", "", false},
		{"/?view=apps&pricing=free", "DISCOVER PUBLIC", true},
		{"/?view=apps", "missing", false},
	} {
		req := httptest.NewRequest("GET", tc.path, nil)
		if tc.query != "" {
			req = httptest.NewRequest("POST", tc.path, strings.NewReader(url.Values{"q": {tc.query}}.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		w := httptest.NewRecorder()
		PublicHandler(w, req, false)
		body := w.Body.String()
		if strings.Contains(body, "Show all apps") || strings.Contains(body, `aria-label="Browse apps"`) {
			t.Fatal("unnecessary filter for a free catalogue")
		}
		if w.Code != 200 || strings.Contains(body, "discover-private") || strings.Contains(body, `href="/apps/discover-public"`) != tc.found || !strings.Contains(body, `href="/?view=apps" aria-current="page"`) {
			t.Errorf("wrong public discovery for %s %q: %d", tc.path, tc.query, w.Code)
		}
	}
}

func TestLegacyKidsHomeLinks(t *testing.T) {
	const owner = "kids-home-redirect"
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true})
	defer auth.RemoveAccountForTest(owner)
	session, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	defer auth.EndSession(session.Token)
	for _, target := range []string{"/?view=kids", "/home?view=kids"} {
		r := httptest.NewRequest("GET", "/apps?view=kids", nil)
		if target == "/home?view=kids" {
			r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
		}
		w := httptest.NewRecorder()
		AppPage(w, r)
		if w.Code != 303 || w.Header().Get("Location") != target {
			t.Fatal(w.Code, w.Header().Get("Location"))
		}
	}
}
