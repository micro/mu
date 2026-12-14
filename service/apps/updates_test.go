package apps

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"mu/internal/auth"
	"mu/internal/data"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func updateFixture(t *testing.T) (App, catalogEntry, CreateRequest, []byte) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	a := &App{ID: "update-id", Slug: "update-fixture", AuthorID: "owner", Name: "Old", HTML: "<p>old</p>", Public: true, Price: 7}
	mutex.Lock()
	apps[a.Slug] = a
	mutex.Unlock()
	t.Cleanup(func() { mutex.Lock(); delete(apps, a.Slug); mutex.Unlock() })
	e, body := catalogTestData(t, a.Slug)
	e.Package = "https://catalog.test/app.json"
	e.Version = "next"
	var spec CreateRequest
	json.Unmarshal(body, &spec)
	recordInstallation(a.Slug, "https://catalog.test/index.json", catalogEntry{Slug: a.Slug, SHA256: "previous", Version: "previous"})
	mutex.RLock()
	copy := installedCopy(a)
	mutex.RUnlock()
	return copy, e, spec, body
}
func TestCatalogUpdatePreservesIdentityAndData(t *testing.T) {
	a, e, spec, _ := updateFixture(t)
	if err := applyCatalogUpdate(a.Slug, a.AuthorID, appFingerprint(&a), a.Installation.Catalog, e, spec, false); err != nil {
		t.Fatal(err)
	}
	mutex.RLock()
	updated := installedCopy(apps[a.Slug])
	mutex.RUnlock()
	if updated.ID != a.ID || updated.Slug != a.Slug || updated.AuthorID != a.AuthorID || !updated.Public || updated.Price != 7 || updated.HTML != spec.HTML || updated.Installation.SHA256 != e.SHA256 {
		t.Fatalf("update changed identity/settings or missed code: %+v", updated)
	}
	if len(updated.Versions) != 2 || updated.Versions[0].HTML != a.HTML {
		t.Fatal("previous code not retained")
	}
	if err := applyCatalogUpdate(a.Slug, "other", appFingerprint(&updated), a.Installation.Catalog, e, spec, false); err == nil {
		t.Fatal("wrong owner allowed")
	}
	if err := applyCatalogUpdate(a.Slug, a.AuthorID, appFingerprint(&a), a.Installation.Catalog, e, spec, false); err == nil {
		t.Fatal("stale review allowed")
	}
}
func TestAutomaticUpdatesRequireOptInAndUnchangedCode(t *testing.T) {
	a, e, _, body := updateFixture(t)
	snapshot := catalogSnapshot{URL: a.Installation.Catalog, Entries: []catalogEntry{e}}
	calls := 0
	fetch := func(context.Context, string, int64) ([]byte, error) { calls++; return body, nil }
	updateInstalledApps(context.Background(), snapshot, fetch)
	if calls != 0 {
		t.Fatal("updated without opt-in")
	}
	mutex.Lock()
	apps[a.Slug].Installation.Auto = true
	apps[a.Slug].HTML = "local edit"
	mutex.Unlock()
	updateInstalledApps(context.Background(), snapshot, fetch)
	if calls != 0 {
		t.Fatal("overwrote local edit")
	}
	mutex.Lock()
	apps[a.Slug].HTML = a.HTML
	mutex.Unlock()
	updateInstalledApps(context.Background(), snapshot, fetch)
	if calls != 1 || GetApp(a.Slug).Installation.SHA256 != e.SHA256 {
		t.Fatal("opted-in update missing")
	}
	updateInstalledApps(context.Background(), snapshot, fetch)
	if calls != 1 {
		t.Fatal("downloaded unchanged version")
	}
}
func TestUpdateRejectsTamperingAndRevokedOptIn(t *testing.T) {
	a, e, spec, body := updateFixture(t)
	fetch := func(context.Context, string, int64) ([]byte, error) { return append(body, ' '), nil }
	if _, err := downloadUpdate(context.Background(), e, fetch); err == nil {
		t.Fatal("accepted wrong checksum")
	}
	e.SHA256 = fmt.Sprintf("%x", sha256.Sum256([]byte("{}")))
	if err := applyCatalogUpdate(a.Slug, a.AuthorID, appFingerprint(&a), a.Installation.Catalog, e, spec, true); err == nil {
		t.Fatal("accepted revoked automatic update")
	}
}
func TestUpdatesRequireAdminAndCSRF(t *testing.T) {
	defer awaitCatalog(context.Background())
	a, _, _, _ := updateFixture(t)
	auth.SetAccountForTest(&auth.Account{ID: "owner", Admin: true, Approved: true})
	defer auth.RemoveAccountForTest("owner")
	session, err := auth.CreateSession("owner")
	if err != nil {
		t.Fatal(err)
	}
	defer auth.EndSession(session.Token)
	fetch := func(context.Context, string, int64) ([]byte, error) { return []byte("[]"), nil }
	w := httptest.NewRecorder()
	serveUpdates(w, httptest.NewRequest("GET", "/apps/-/updates", nil), fetch)
	if w.Code != http.StatusForbidden {
		t.Fatal("anonymous update page allowed")
	}
	req := httptest.NewRequest("POST", "/apps/-/updates", strings.NewReader("action=auto&app="+a.Slug+"&enabled=yes"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
	w = httptest.NewRecorder()
	serveUpdates(w, req, fetch)
	if w.Code != http.StatusForbidden || GetApp(a.Slug).Installation.Auto {
		t.Fatal("accepted missing CSRF")
	}
}

func TestUpdatePageFlowRetainsSavedPlaylists(t *testing.T) {
	a, e, _, body := updateFixture(t)
	t.Setenv("APPS_CATALOG_URL", a.Installation.Catalog)
	auth.SetAccountForTest(&auth.Account{ID: a.AuthorID, Admin: true, Approved: true})
	defer auth.RemoveAccountForTest(a.AuthorID)
	session, err := auth.CreateSession(a.AuthorID)
	if err != nil {
		t.Fatal(err)
	}
	defer auth.EndSession(session.Token)
	catalogCache.Lock()
	catalogCache.snapshot = catalogSnapshot{URL: a.Installation.Catalog, Fetched: time.Now(), Entries: []catalogEntry{e}}
	catalogCache.lastErr = nil
	catalogCache.Unlock()
	key := "apps/" + a.Slug + "/" + a.AuthorID + ".json"
	if err := data.SaveJSON(key, map[string]any{"playlists": "saved videos"}); err != nil {
		t.Fatal(err)
	}
	fetch := func(context.Context, string, int64) ([]byte, error) { return body, nil }
	post := func(values url.Values) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/apps/-/updates", strings.NewReader(values.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
		r.Header.Set("X-CSRF-Token", auth.CSRFToken(r))
		w := httptest.NewRecorder()
		serveUpdates(w, r, fetch)
		return w
	}
	w := post(url.Values{"action": {"auto"}, "app": {a.Slug}, "enabled": {"yes"}})
	if w.Code != 303 || !GetApp(a.Slug).Installation.Auto {
		t.Fatalf("enable: %d %s", w.Code, w.Body)
	}
	w = post(url.Values{"action": {"update"}, "app": {a.Slug}, "source": {e.Slug}, "sha256": {e.SHA256}, "revision": {appFingerprint(&a)}})
	if w.Code != 303 {
		t.Fatalf("update: %d %s", w.Code, w.Body)
	}
	if loadStore(key)["playlists"] != "saved videos" {
		t.Fatal("lost saved data")
	}
	r := httptest.NewRequest("POST", "/apps/"+a.Slug+"/versions", strings.NewReader("version=1"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
	w = httptest.NewRecorder()
	handleVersions(w, r, a.Slug)
	if w.Code != 303 || GetApp(a.Slug).Installation.Auto || GetApp(a.Slug).HTML != a.HTML {
		t.Fatal("restore did not restore code and stop automatic updates")
	}
}

func TestSyncRefreshesRecentSnapshot(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("APPS_CATALOG_URL", defaultCatalogURL)
	t.Setenv(xyzSyncSetting, "on")
	catalogCache.Lock()
	previous := catalogCache.snapshot
	catalogCache.snapshot = catalogSnapshot{URL: defaultCatalogURL, Fetched: time.Now()}
	catalogCache.lastErr = nil
	catalogCache.Unlock()
	defer func() { catalogCache.Lock(); catalogCache.snapshot = previous; catalogCache.Unlock() }()
	calls := 0
	syncUpdates(func(_ context.Context, address string, _ int64) ([]byte, error) {
		calls++
		return []byte("[]"), nil
	})
	if calls != 1 {
		t.Fatalf("expected a fresh catalogue request, got %d", calls)
	}
}
