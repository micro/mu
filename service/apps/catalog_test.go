package apps

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mu/internal/auth"
)

func catalogTestData(t *testing.T, slug string) (catalogEntry, []byte) {
	t.Helper()
	body, err := json.Marshal(CreateRequest{Name: "Catalogue test", Slug: slug, HTML: "<p>Installed</p>", Public: true, Price: 100})
	if err != nil {
		t.Fatal(err)
	}
	return catalogEntry{Slug: slug, Name: "Catalogue test", Package: "packages/" + slug + ".json", SHA256: fmt.Sprintf("%x", sha256.Sum256(body))}, body
}
func TestCatalogRefreshDiscoversAppsWithoutRuntimeChanges(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("APPS_CATALOG_URL", "https://catalog.test/discovery.json")
	first, _ := catalogTestData(t, "catalog-first")
	second, _ := catalogTestData(t, "catalog-second")
	entries := []catalogEntry{first}
	calls := 0
	fail := false
	fetch := func(_ context.Context, target string, _ int64) ([]byte, error) {
		calls++
		if fail {
			return nil, fmt.Errorf("offline")
		}
		return json.Marshal(entries)
	}
	a, err := completedCatalog(false, fetch)
	if err != nil || len(a.Entries) != 1 {
		t.Fatalf("initial: %+v %v", a, err)
	}
	entries = append(entries, second)
	a, err = currentCatalog(context.Background(), false, fetch)
	if err != nil || len(a.Entries) != 1 || calls != 1 {
		t.Fatal("cache was not reused")
	}
	a, err = completedCatalog(true, fetch)
	if err != nil || len(a.Entries) != 2 || calls != 2 {
		t.Fatal("refresh did not discover the new app")
	}
	if a.Entries[0].Package != "https://catalog.test/packages/catalog-first.json" {
		t.Fatal("relative package URL not resolved")
	}
	fail = true
	stale, err := completedCatalog(true, fetch)
	if err == nil || len(stale.Entries) != 2 {
		t.Fatal("failed refresh discarded saved catalogue")
	}
	// A restart retains the last valid index on disk.
	catalogCache.Lock()
	catalogCache.snapshot = catalogSnapshot{}
	catalogCache.attempted = time.Time{}
	catalogCache.Unlock()
	restored, err := currentCatalog(context.Background(), false, fetch)
	if err != nil || len(restored.Entries) != 2 {
		t.Fatal("saved catalogue was not restored")
	}
}
func TestCatalogRejectsInvalidIndexes(t *testing.T) {
	valid, _ := catalogTestData(t, "catalog-validation")
	for _, change := range []func(*catalogEntry){
		func(e *catalogEntry) { e.Package = "http://unsafe.test/app.json" },
		func(e *catalogEntry) { e.Package = "https://user:secret@unsafe.test/app.json" },
		func(e *catalogEntry) { e.SHA256 = "invalid" },
		func(e *catalogEntry) { e.Slug = "../../escape" },
	} {
		entry := valid
		change(&entry)
		body, _ := json.Marshal([]catalogEntry{entry})
		if _, err := parseCatalog(body, defaultCatalogURL); err == nil {
			t.Fatalf("accepted %+v", entry)
		}
	}
	body, _ := json.Marshal([]catalogEntry{valid, valid})
	if _, err := parseCatalog(body, defaultCatalogURL); err == nil {
		t.Fatal("accepted duplicate slug")
	}
}
func TestCatalogInstallBoundaries(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, tc := range []struct {
		name                                  string
		admin, csrf, tamper, changed, retired bool
		want                                  int
	}{
		{"admin", true, true, false, false, false, 303},
		{"member", false, true, false, false, false, 403},
		{"csrf", true, false, false, false, false, 403},
		{"tampered", true, true, true, false, false, 502},
		{"changed", true, true, false, true, false, 409},
		{"retired", true, true, false, false, true, 409},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := "https://catalog.test/" + tc.name + ".json"
			t.Setenv("APPS_CATALOG_URL", source)
			owner := "catalog-install-" + tc.name
			auth.SetAccountForTest(&auth.Account{ID: owner, Name: owner, Admin: tc.admin, Approved: true})
			defer auth.RemoveAccountForTest(owner)
			session, err := auth.CreateSession(owner)
			if err != nil {
				t.Fatal(err)
			}
			defer auth.EndSession(session.Token)
			entry, packageBody := catalogTestData(t, "catalog-app-"+tc.name)
			entry.Retired = tc.retired
			digest := entry.SHA256
			if tc.changed {
				digest = strings.Repeat("0", 64)
			}
			form := url.Values{"action": {"install"}, "slug": {entry.Slug}, "sha256": {digest}}
			r := httptest.NewRequest(http.MethodPost, "/apps/-/catalog", strings.NewReader(form.Encode()))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
			if tc.csrf {
				r.Header.Set("X-CSRF-Token", auth.CSRFToken(r))
			}
			fetch := func(_ context.Context, target string, _ int64) ([]byte, error) {
				if target == source {
					return json.Marshal([]catalogEntry{entry})
				}
				if tc.tamper {
					return []byte("tampered"), nil
				}
				return packageBody, nil
			}
			_, _ = completedCatalog(false, fetch)
			w := httptest.NewRecorder()
			serveCatalog(w, r, fetch)
			if w.Code != tc.want {
				t.Fatalf("status %d: %s", w.Code, w.Body.String())
			}
			a := GetApp(entry.Slug)
			if tc.want == 303 {
				if a == nil || a.AuthorID != owner || a.Public || a.Unlisted || a.Price != 0 || a.Installation == nil || a.Installation.SHA256 != entry.SHA256 || a.Installation.Auto {
					t.Fatalf("wrong install ownership or visibility: %+v", a)
				}
			} else if a != nil {
				t.Fatal("failed request installed an app")
			}
		})
	}
}
func TestCatalogBrowseDoesNotInstallApps(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("APPS_CATALOG_URL", "https://catalog.test/browse.json")
	entry, _ := catalogTestData(t, "catalog-browse-only")
	fetch := func(context.Context, string, int64) ([]byte, error) { return json.Marshal([]catalogEntry{entry}) }
	_, _ = completedCatalog(false, fetch)
	w := httptest.NewRecorder()
	serveCatalog(w, httptest.NewRequest(http.MethodGet, "/apps/-/catalog", nil), fetch)
	if w.Code != 200 || !strings.Contains(w.Body.String(), entry.Name) || strings.Contains(w.Body.String(), `value="install"`) {
		t.Fatal("guest catalogue rendering failed")
	}
	if GetApp(entry.Slug) != nil {
		t.Fatal("browsing installed an app")
	}
}

// Run against an XYZ checkout to verify every published package can be imported.
func TestXYZCatalogPackages(t *testing.T) {
	root := os.Getenv("XYZ_CHECKOUT")
	if root == "" {
		t.Skip("set XYZ_CHECKOUT to verify real catalogue packages")
	}
	body, err := os.ReadFile(filepath.Join(root, "catalog.json"))
	if err != nil {
		t.Fatal(err)
	}
	entries, err := parseCatalog(body, defaultCatalogURL)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		path := strings.TrimPrefix(entry.Package, "https://raw.githubusercontent.com/micro/xyz/main/")
		body, err := os.ReadFile(filepath.Join(root, path))
		if err != nil {
			t.Fatal(err)
		}
		if fmt.Sprintf("%x", sha256.Sum256(body)) != entry.SHA256 {
			t.Fatal("wrong package checksum", entry.Slug)
		}
		spec, err := readInstallation(strings.NewReader(string(body)))
		if err != nil {
			t.Fatal(entry.Slug, err)
		}
		if issues := runtimeIssues(spec.HTML); len(issues) > 0 {
			t.Fatal(entry.Slug, issues)
		}
	}
}

func completedCatalog(refresh bool, fetch catalogFetch) (catalogSnapshot, error) {
	currentCatalog(context.Background(), refresh, fetch)
	if err := awaitCatalog(context.Background()); err != nil {
		return catalogSnapshot{}, err
	}
	catalogCache.Lock()
	defer catalogCache.Unlock()
	return catalogCache.snapshot, catalogCache.lastErr
}
func TestCatalogRefreshDoesNotBlockReaders(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("APPS_CATALOG_URL", "https://catalog.test/nonblocking.json")
	entry, _ := catalogTestData(t, "catalog-nonblocking")
	initial := func(context.Context, string, int64) ([]byte, error) { return json.Marshal([]catalogEntry{entry}) }
	completedCatalog(false, initial)
	release := make(chan struct{})
	started := make(chan struct{})
	slow := func(ctx context.Context, _ string, _ int64) ([]byte, error) {
		close(started)
		select {
		case <-release:
			return json.Marshal([]catalogEntry{entry})
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	snapshot, err := currentCatalog(context.Background(), true, slow)
	if !errors.Is(err, errCatalogLoading) || len(snapshot.Entries) != 1 {
		t.Fatal("refresh lost cached content")
	}
	<-started
	read := make(chan catalogSnapshot, 1)
	go func() { snapshot, _ := currentCatalog(context.Background(), false, slow); read <- snapshot }()
	select {
	case snapshot := <-read:
		if len(snapshot.Entries) != 1 {
			t.Fatal("reader lost cached catalogue")
		}
	case <-time.After(time.Second):
		t.Fatal("reader blocked on network")
	}
	close(release)
	awaitCatalog(context.Background())
}

func TestCatalogueReplacementValidation(t *testing.T) {
	old, _ := catalogTestData(t, "old-app")
	newApp, _ := catalogTestData(t, "new-app")
	third, _ := catalogTestData(t, "third-app")
	parse := func(entries ...catalogEntry) error {
		body, _ := json.Marshal(entries)
		_, err := parseCatalog(body, defaultCatalogURL)
		return err
	}
	old.SupersededBy = newApp.Slug
	if err := parse(old, newApp, third); err != nil {
		t.Fatal(err)
	}
	if err := parse(old, third); err == nil {
		t.Fatal("missing replacement accepted")
	}
	newApp.SupersededBy = third.Slug
	if err := parse(old, newApp, third); err == nil {
		t.Fatal("replacement chain accepted")
	}
	old.SupersededBy = old.Slug
	if err := parse(old, newApp, third); err == nil {
		t.Fatal("self replacement accepted")
	}
}

func TestCatalogueRetirementValidation(t *testing.T) {
	old, _ := catalogTestData(t, "catalog-retired")
	current, _ := catalogTestData(t, "catalog-current")
	old.Retired = true
	parse := func(entries ...catalogEntry) error {
		body, _ := json.Marshal(entries)
		_, err := parseCatalog(body, defaultCatalogURL)
		return err
	}
	if err := parse(old, current); err != nil {
		t.Fatal(err)
	}
	current.SupersededBy = old.Slug
	if err := parse(old, current); err == nil {
		t.Fatal("retired replacement accepted")
	}
	current.SupersededBy = ""
	old.Placements = []string{"home"}
	if err := parse(old, current); err == nil {
		t.Fatal("retired placement accepted")
	}
	old.Placements = nil
	old.SupersededBy = current.Slug
	if err := parse(old, current); err == nil {
		t.Fatal("ambiguous retirement accepted")
	}
}
