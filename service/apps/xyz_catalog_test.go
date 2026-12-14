package apps

import (
	"context"
	"crypto/sha256"
	"fmt"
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
