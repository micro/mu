package apps

import (
	"mu/internal/auth"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestUnlistedSharingAndRevocation(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "sharing-owner"
	const viewer = "sharing-viewer"
	auth.SetAccountForTest(&auth.Account{ID: owner, Name: "Owner", Approved: true})
	defer auth.RemoveAccountForTest(owner)
	auth.SetAccountForTest(&auth.Account{ID: viewer, Name: "Viewer", Approved: true})
	defer auth.RemoveAccountForTest(viewer)
	sess, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	a, err := CreateApp(owner, "Family game", "family-sharing-test", "Family game", "", "<p>family exercise</p>", "kids", 0, false, "")
	if err != nil {
		t.Fatal(err)
	}
	share := func(visibility string, csrf bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/apps/"+a.Slug+"/share", strings.NewReader(url.Values{"visibility": {visibility}}.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.AddCookie(&http.Cookie{Name: "session", Value: sess.Token})
		if csrf {
			r.Header.Set("X-CSRF-Token", auth.CSRFToken(r))
		}
		w := httptest.NewRecorder()
		Handler(w, r)
		return w
	}
	if w := share("unlisted", false); w.Code != 403 {
		t.Fatalf("CSRF: %d", w.Code)
	}
	if w := share("unlisted", true); w.Code != 303 {
		t.Fatalf("share: %d %s", w.Code, w.Body.String())
	}
	for _, suffix := range []string{"", "?raw=1", "/icon.svg"} {
		w := httptest.NewRecorder()
		Handler(w, httptest.NewRequest("GET", "/apps/"+a.Slug+suffix, nil))
		if w.Code != 200 || w.Header().Get("X-Robots-Tag") == "" {
			t.Fatalf("guest %s: %d", suffix, w.Code)
		}
	}
	for _, suffix := range []string{"/share", "/edit", "/versions"} {
		w := httptest.NewRecorder()
		Handler(w, httptest.NewRequest("GET", "/apps/"+a.Slug+suffix, nil))
		if w.Code != 404 {
			t.Fatalf("private control %s: %d", suffix, w.Code)
		}
	}
	if got := directoryApps([]*App{a}, "", directoryView{}); len(got) != 0 {
		t.Fatal("unlisted app in directory")
	}
	viewerSession, err := auth.CreateSession(viewer)
	if err != nil {
		t.Fatal(err)
	}
	store := httptest.NewRequest("POST", "/apps/"+a.Slug+"/sdk/store", strings.NewReader(`{"op":"set","key":"saved","value":true}`))
	store.Header.Set("Content-Type", "application/json")
	store.AddCookie(&http.Cookie{Name: "session", Value: viewerSession.Token})
	store.Header.Set("X-CSRF-Token", auth.CSRFToken(store))
	stored := httptest.NewRecorder()
	Handler(stored, store)
	if stored.Code != http.StatusOK {
		t.Fatalf("unlisted runtime storage: %d %s", stored.Code, stored.Body.String())
	}
	if len(ByAuthor(owner)) != 0 {
		t.Fatal("unlisted app in public collection")
	}
	if w := share("public", true); w.Code != 303 {
		t.Fatal(w.Code)
	}
	if len(ByAuthor(owner)) != 1 {
		t.Fatal("public app missing")
	}
	if w := share("private", true); w.Code != 303 {
		t.Fatal(w.Code)
	}
	w := httptest.NewRecorder()
	Handler(w, httptest.NewRequest("GET", "/apps/"+a.Slug+"?raw=1", nil))
	if w.Code != 404 {
		t.Fatal("private revocation failed")
	}
}

func TestShareAndPricingSaveIndependently(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a := deviceFixture(t)
	auth.SetAccountForTest(&auth.Account{ID: a.AuthorID, Approved: true})
	defer auth.RemoveAccountForTest(a.AuthorID)
	session, err := auth.CreateSession(a.AuthorID)
	if err != nil {
		t.Fatal(err)
	}
	defer auth.EndSession(session.Token)
	save := func(tab string, fields url.Values) {
		t.Helper()
		path := "/apps/" + a.Slug + "/share" + tab
		r := httptest.NewRequest("POST", path, strings.NewReader(fields.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
		r.Header.Set("X-CSRF-Token", auth.CSRFToken(r))
		w := httptest.NewRecorder()
		Handler(w, r)
		if w.Code != 303 || w.Header().Get("Location") != path {
			t.Fatalf("save %s: %d %s", path, w.Code, w.Body.String())
		}
	}
	save("?view=payments", url.Values{"pricing": {"hour"}, "credits": {"7"}, "visibility": {"private"}})
	if got := GetApp(a.Slug); !got.Public || got.Price != 7 {
		t.Fatal("pricing save changed visibility or lost price")
	}
	save("", url.Values{"visibility": {"private"}, "pricing": {"free"}})
	if got := GetApp(a.Slug); got.Public || got.Price != 7 {
		t.Fatal("sharing save changed price or lost visibility")
	}
}
