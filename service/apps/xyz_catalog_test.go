package apps

import (
	"context"
	"crypto/sha256"
	"fmt"

	"mu/internal/service"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestXYZSyncKeepsExistingAppsAndSharesCatalog(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv(xyzSyncSetting, "on")
	const occupied = "xyz-sync-private-fixture"
	const public = "xyz-sync-public-fixture"
	private := &App{ID: "existing-private", Slug: occupied, AuthorID: "alice", HTML: "<p>Local edit</p>"}
	published := &App{ID: "existing-public", Slug: public, AuthorID: "alice", Name: "Test App", HTML: "<p>Official</p>", Public: true}
	mutex.Lock()
	apps[occupied], apps[public] = private, published
	mutex.Unlock()
	t.Cleanup(func() {
		mutex.Lock()
		delete(apps, occupied)
		delete(apps, public)
		delete(apps, "xyz-"+occupied)
		mutex.Unlock()
	})
	makeEntry := func(slug, content, version string) (catalogEntry, []byte) {
		payload := fmt.Appendf(nil, `{"slug":%q,"name":"Test App","html":%q}`, slug, content)
		return catalogEntry{Slug: slug, Name: "Test App", Version: version, Package: "https://raw.githubusercontent.com/micro/xyz/main/packages/" + slug + ".json",
			SHA256: fmt.Sprintf("%x", sha256.Sum256(payload))}, payload
	}
	privateEntry, privatePayload := makeEntry(occupied, "<p>Catalogue copy</p>", "1")
	publicEntry, publicPayload := makeEntry(public, published.HTML, "1")
	nextEntry, nextPayload := makeEntry(public, "<p>New version</p>", "2")
	fetch := func(_ context.Context, address string, _ int64) ([]byte, error) {
		switch address {
		case privateEntry.Package:
			return privatePayload, nil
		case publicEntry.Package:
			return publicPayload, nil
		default:
			t.Fatalf("unexpected download: %s", address)
			return nil, nil
		}
	}
	snapshot := catalogSnapshot{URL: defaultCatalogURL, Entries: []catalogEntry{privateEntry, publicEntry}}
	ctx := context.Background()
	syncXYZApps(ctx, snapshot, fetch)
	syncXYZApps(ctx, snapshot, fetch)
	if a := GetApp(occupied); a.ID != private.ID || a.Public || a.HTML != "<p>Local edit</p>" {
		t.Fatalf("private app changed: %+v", a)
	}
	if a := GetApp("xyz-" + occupied); a == nil || !a.Public || !isManagedXYZ(a) {
		t.Fatal("catalogue app missing")
	}
	if a := GetApp(public); a.ID != published.ID || a.AuthorID != "alice" || !isManagedXYZ(a) {
		t.Fatal("existing public app was not linked in place")
	}
	if PublicXYZSlug(occupied) != "xyz-"+occupied {
		t.Fatal("showcase link must use the managed copy")
	}
	snapshot.Entries = []catalogEntry{nextEntry}
	publicPayload = nextPayload
	t.Setenv(xyzSyncSetting, "off")
	updateInstalledApps(ctx, snapshot, fetch)
	if GetApp(public).HTML != "<p>Official</p>" {
		t.Fatal("disabled sync updated the app")
	}
	t.Setenv(xyzSyncSetting, "on")
	updateInstalledApps(ctx, snapshot, fetch)
	if a := GetApp(public); a.ID != published.ID || a.HTML != "<p>New version</p>" {
		t.Fatal("update replaced the app identity or did not apply")
	}
}

func TestCatalogueSourceFingerprint(t *testing.T) {
	a := &App{Name: "A", Description: "é", HTML: "<p>✓</p>"}
	if got := catalogueSourceFingerprint(a); got != "a0d3fc42790f49cd4394cb118d2acc79b1e5bab49605f9232a9ec505f01a7df0" {
		t.Fatalf("source fingerprint: %s", got)
	}
}

func TestXYZReconcilesVerifiedOlderPublicCopy(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv(xyzSyncSetting, "on")
	const slug = "xyz-reconcile-fixture"
	const duplicate = "xyz-" + slug
	local := &App{ID: "old-id", Slug: slug, Name: "Reconcile", HTML: "<p>Older version</p>", AuthorID: "alice", Public: true, Installs: 42}
	payload := fmt.Appendf(nil, `{"slug":%q,"name":"Reconcile","html":"<p>Latest version</p>"}`, slug)
	entry := catalogEntry{Slug: slug, Name: "Reconcile", Version: "2",
		Package: "https://raw.githubusercontent.com/micro/xyz/main/packages/" + slug + ".json",
		SHA256:  fmt.Sprintf("%x", sha256.Sum256(payload))}
	snapshot := catalogSnapshot{URL: defaultCatalogURL, Entries: []catalogEntry{entry}}
	fetch := func(_ context.Context, _ string, _ int64) ([]byte, error) {
		return payload, nil
	}
	mutex.Lock()
	apps[slug] = local
	mutex.Unlock()
	t.Cleanup(func() {
		mutex.Lock()
		delete(apps, slug)
		delete(apps, duplicate)
		mutex.Unlock()
	})
	ctx := context.Background()
	if failures := syncXYZApps(ctx, snapshot, fetch); failures != 0 {
		t.Fatal(failures)
	}
	copy := GetApp(duplicate)
	if copy == nil || !copy.Public || local.Installation != nil {
		t.Fatal("unverified app was adopted")
	}
	copyID := copy.ID
	// Two real app records exist from an earlier release of Mu.
	entry.PriorFingerprints = []string{catalogueSourceFingerprint(local)}
	snapshot.Entries[0] = entry
	for range 2 {
		if failures := syncXYZApps(ctx, snapshot, fetch); failures != 0 {
			t.Fatal(failures)
		}
	}
	if a := GetApp(slug); a.ID != "old-id" || a.AuthorID != "alice" || a.Installs != 42 || !isManagedXYZ(a) || a.HTML != "<p>Latest version</p>" {
		t.Fatal("canonical identity or update lost")
	}
	if len(local.Versions) != 2 || local.Versions[0].HTML != "<p>Older version</p>" {
		t.Fatal("original version not retained")
	}
	if a := GetApp(duplicate); a == nil || a.ID != copyID || !a.Public {
		t.Fatal("existing copy's link or storage identity was lost")
	}
	if PublicXYZSlug(slug) != slug {
		t.Fatal("catalogue must resolve to the canonical slug")
	}
	for _, list := range [][]*App{Public(), SearchApps("Reconcile"), ByAuthor(copy.AuthorID)} {
		for _, a := range list {
			if a.Slug == duplicate {
				t.Fatal("duplicate remains discoverable")
			}
		}
	}
	rr := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/apps", nil)
	req.Header.Set("Accept", "application/json")
	handleList(rr, req)
	if rr.Code != 200 || !strings.Contains(rr.Body.String(), `"slug":"`+slug+`"`) || strings.Contains(rr.Body.String(), `"slug":"`+duplicate+`"`) {
		t.Fatal("directory JSON did not omit the duplicate")
	}
	mutex.Lock()
	local.HTML = "<p>Older version</p>"
	latestFingerprint := local.Installation.Fingerprint
	local.Installation.Fingerprint = appFingerprint(local)
	hidden := duplicateXYZLocked(copy)
	local.Installation.Fingerprint = latestFingerprint
	mutex.Unlock()
	if hidden {
		t.Fatal("different installed versions must remain discoverable")
	}
	mutex.Lock()
	local.HTML = "<p>Local edit</p>"
	hidden = duplicateXYZLocked(copy)
	mutex.Unlock()
	if hidden {
		t.Fatal("distinct local edit must not suppress a separate managed copy")
	}
	mutex.Lock()
	local.HTML = "<p>Latest version</p>"
	local.Public = false
	hidden = duplicateXYZLocked(copy)
	mutex.Unlock()
	if hidden {
		t.Fatal("withdrawn original must not suppress the public copy")
	}
}

func TestXYZSupersessionPreservesOldApp(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const oldSlug, newSlug = "xyz-retired-fixture", "xyz-replacement-fixture"
	old := &App{ID: "retired-id", Slug: oldSlug, Name: "Old app", HTML: "<p>Old</p>", Public: true}
	replacement := &App{ID: "replacement-id", Slug: newSlug, Name: "New app", HTML: "<p>New</p>", Public: true}
	for _, a := range []*App{old, replacement} {
		a.Installation = &Installation{Catalog: defaultCatalogURL, Managed: true, Slug: a.Slug, Fingerprint: appFingerprint(a), SHA256: "old-version"}
	}
	mutex.Lock()
	apps[oldSlug], apps[newSlug] = old, replacement
	mutex.Unlock()
	t.Cleanup(func() {
		mutex.Lock()
		delete(apps, oldSlug)
		delete(apps, newSlug)
		mutex.Unlock()
	})
	snapshot := catalogSnapshot{URL: defaultCatalogURL, Entries: []catalogEntry{
		{Slug: oldSlug, SupersededBy: newSlug},
		{Slug: newSlug, SHA256: "current-version", Package: "https://raw.githubusercontent.com/micro/xyz/main/packages/replacement.json"},
	}}
	if err := markXYZSupersessions(snapshot); err != nil {
		t.Fatal(err)
	}
	if IsDirectoryDuplicate(oldSlug) {
		t.Fatal("an out-of-date replacement must not hide the old app")
	}
	mutex.Lock()
	replacement.Installation.SHA256 = "current-version"
	mutex.Unlock()
	if !IsDirectoryDuplicate(oldSlug) || IsDirectoryDuplicate(newSlug) || GetApp(oldSlug).ID != "retired-id" {
		t.Fatal("expected only the replacement in discovery, with the original link intact")
	}
	var discovered AppSearchResponse
	if err := (Server{}).Search(service.WithAccount(context.Background(), "catalogue-discovery-user"), &AppSearchRequest{Query: "Old app"}, &discovered); err != nil || strings.Contains(discovered.Text, oldSlug) || !strings.Contains(discovered.Text, newSlug) {
		t.Fatal("conversation search must omit retired apps", discovered.Text, err)
	}
	for _, a := range Public() {
		if a.Slug == oldSlug {
			t.Fatal("retired app remains in the public directory")
		}
	}
	mutex.Lock()
	replacement.HTML = "<p>Edited replacement</p>"
	mutex.Unlock()
	if IsDirectoryDuplicate(oldSlug) {
		t.Fatal("edited replacement cannot hide the old app")
	}
	mutex.Lock()
	replacement.HTML = "<p>New</p>"
	old.HTML = "<p>Edited legacy app</p>"
	mutex.Unlock()
	if IsDirectoryDuplicate(oldSlug) {
		t.Fatal("edited old app must remain discoverable")
	}
	mutex.Lock()
	old.HTML = "<p>Old</p>"
	replacement.Public = false
	mutex.Unlock()
	if IsDirectoryDuplicate(oldSlug) {
		t.Fatal("withdrawn replacement must restore discovery")
	}
	mutex.Lock()
	replacement.Public = true
	mutex.Unlock()
	snapshot.Entries[0].SupersededBy = ""
	if err := markXYZSupersessions(snapshot); err != nil {
		t.Fatal(err)
	}
	if IsDirectoryDuplicate(oldSlug) {
		t.Fatal("supersession must be reversible")
	}
}

func TestXYZRetirementPreservesInstalledApp(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv(xyzSyncSetting, "on")
	const slug = "xyz-unlisted-fixture"
	const fresh = "xyz-never-installed-fixture"
	a := &App{ID: "installed-id", Slug: slug, Name: "Retireable utility", HTML: "<p>Existing</p>", Public: true}
	a.Installation = &Installation{Catalog: defaultCatalogURL, Managed: true, Slug: slug, Fingerprint: appFingerprint(a)}
	mutex.Lock()
	apps[slug] = a
	mutex.Unlock()
	t.Cleanup(func() {
		mutex.Lock()
		delete(apps, slug)
		delete(apps, fresh)
		mutex.Unlock()
	})
	entry := func(slug string) catalogEntry {
		return catalogEntry{Slug: slug, Retired: true, Package: "https://raw.githubusercontent.com/micro/xyz/main/packages/" + slug + ".json"}
	}
	snapshot := catalogSnapshot{URL: defaultCatalogURL, Entries: []catalogEntry{entry(slug), entry(fresh)}}
	if err := markXYZSupersessions(snapshot); err != nil {
		t.Fatal(err)
	}
	if !IsDirectoryDuplicate(slug) || GetApp(slug).ID != "installed-id" || !GetApp(slug).Public {
		t.Fatal("retirement must hide discovery without changing the installed app")
	}
	for _, records := range [][]*App{Public(), SearchApps("Retireable utility")} {
		for _, record := range records {
			if record.Slug == slug {
				t.Fatal("retired utility still discoverable")
			}
		}
	}
	fetch := func(_ context.Context, address string, _ int64) ([]byte, error) {
		t.Fatalf("unexpected retirement package download: %s", address)
		return nil, nil
	}
	syncXYZApps(context.Background(), snapshot, fetch)
	if GetApp(fresh) != nil {
		t.Fatal("retired utility automatically installed")
	}
	mutex.Lock()
	a.HTML = "<p>Local changes</p>"
	mutex.Unlock()
	if IsDirectoryDuplicate(slug) {
		t.Fatal("retirement must not hide a local edit")
	}
	mutex.Lock()
	a.HTML = "<p>Existing</p>"
	mutex.Unlock()
	snapshot.Entries[0].Retired = false
	if err := markXYZSupersessions(snapshot); err != nil {
		t.Fatal(err)
	}
	if IsDirectoryDuplicate(slug) {
		t.Fatal("retirement not reversible")
	}
}

func TestXYZRetirementDoesNotCreateCollisionCopy(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv(xyzSyncSetting, "on")
	const slug = "retired-collision-fixture"
	local := &App{ID: "local-retired-collision", Slug: slug, Name: "Local app", HTML: "<p>Local work</p>", Public: true}
	mutex.Lock()
	apps[slug] = local
	mutex.Unlock()
	t.Cleanup(func() {
		mutex.Lock()
		delete(apps, slug)
		for key, a := range apps {
			if isManagedXYZ(a) && a.Installation.Slug == slug {
				delete(apps, key)
			}
		}
		mutex.Unlock()
	})
	entry := catalogEntry{Slug: slug, Retired: true, Package: "https://raw.githubusercontent.com/micro/xyz/main/packages/" + slug + ".json"}
	spec := CreateRequest{Name: "Catalogue app", HTML: "<p>Catalogue package</p>"}
	if err := addXYZApp(entry, spec); err != nil {
		t.Fatal(err)
	}
	mutex.RLock()
	untouched := local.Installation == nil && local.HTML == "<p>Local work</p>"
	collision := false
	for _, a := range apps {
		if isManagedXYZ(a) && a.Installation.Slug == slug {
			collision = true
		}
	}
	mutex.RUnlock()
	if !untouched || collision {
		t.Fatal("retirement must not modify an unrelated app or install a collision copy")
	}
	mutex.Lock()
	local.Name, local.HTML = spec.Name, spec.HTML
	mutex.Unlock()
	if err := addXYZApp(entry, spec); err != nil {
		t.Fatal(err)
	}
	if err := markXYZSupersessions(catalogSnapshot{URL: defaultCatalogURL, Entries: []catalogEntry{entry}}); err != nil {
		t.Fatal(err)
	}
	if !IsDirectoryDuplicate(slug) || GetApp(slug).ID != "local-retired-collision" {
		t.Fatal("verified legacy installation should be adopted in place and retired")
	}
}
