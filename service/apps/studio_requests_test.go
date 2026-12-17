package apps

import (
	"mu/internal/userdb"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestStudioRequestsOnlyAdoptsManagedCatalogue(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	managed := &App{Slug: "xyz-requests", ID: "legacy-board", AuthorID: "operator", Public: true, Installation: &Installation{Managed: true, Catalog: defaultCatalogURL, Slug: "requests"}}
	managed.Installation.Fingerprint = appFingerprint(managed)
	unrelated := &App{Slug: "requests", ID: "unrelated", AuthorID: "someone", Public: true}
	mutex.Lock()
	previousManaged, previousUnrelated := apps[managed.Slug], apps[unrelated.Slug]
	apps[managed.Slug], apps[unrelated.Slug] = managed, unrelated
	mutex.Unlock()
	defer func() {
		mutex.Lock()
		defer mutex.Unlock()
		if previousManaged == nil {
			delete(apps, managed.Slug)
		} else {
			apps[managed.Slug] = previousManaged
		}
		if previousUnrelated == nil {
			delete(apps, unrelated.Slug)
		} else {
			apps[unrelated.Slug] = previousUnrelated
		}
	}()
	a, err := userdb.Create("apps/"+managed.Slug, "legacy-owner", "posts", map[string]interface{}{"title": "My request"}, true)
	if err != nil {
		t.Fatal(err)
	}
	b, err := userdb.Create("apps/"+unrelated.Slug, "someone", "posts", map[string]interface{}{"title": "Unrelated"}, true)
	if err != nil {
		t.Fatal(err)
	}
	// Metadata survives local edits but is insufficient to authorize adoption.
	mutex.Lock()
	managed.HTML = "<p>Locally repurposed</p>"
	mutex.Unlock()
	if IsDirectoryDuplicate(managed.Slug) {
		t.Fatal("locally modified board hidden")
	}
	if err = PrepareStudioRequests(); err != nil {
		t.Fatal(err)
	}
	if _, err = userdb.Get("apps/"+managed.Slug, "", "posts", a.ID); err != nil {
		t.Fatal("locally modified board data moved")
	}
	if ns, err := studioRequestsDB(managed.Slug, "posts"); err != nil || ns != "apps/"+managed.Slug {
		t.Fatalf("modified app namespace %s %v", ns, err)
	}
	w := httptest.NewRecorder()
	Handler(w, httptest.NewRequest(http.MethodGet, "/apps/"+managed.Slug, nil))
	if w.Header().Get("Location") == "/studio?view=requests" {
		t.Fatal("locally modified board redirected")
	}
	mutex.Lock()
	managed.HTML = ""
	mutex.Unlock()
	if !IsDirectoryDuplicate(managed.Slug) || IsDirectoryDuplicate(unrelated.Slug) {
		t.Fatal("native replacement must only suppress the managed legacy board")
	}
	if err = PrepareStudioRequests(); err != nil {
		t.Fatal(err)
	}
	if _, err = userdb.Get(StudioRequestsNamespace, "", "posts", a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = userdb.Get(StudioRequestsNamespace, "", "posts", b.ID); err == nil {
		t.Fatal("unrelated data adopted")
	}
	if _, err = userdb.Get("apps/"+unrelated.Slug, "", "posts", b.ID); err != nil {
		t.Fatal(err)
	}
	if ns, err := studioRequestsDB(managed.Slug, "posts"); err != nil || ns != StudioRequestsNamespace {
		t.Fatalf("%s %v", ns, err)
	}
	if ns, err := studioRequestsDB(unrelated.Slug, "posts"); err != nil || ns != "apps/requests" {
		t.Fatalf("%s %v", ns, err)
	}
	w = httptest.NewRecorder()
	Handler(w, httptest.NewRequest(http.MethodGet, "/apps/"+managed.Slug, nil))
	if w.Code != 302 || w.Header().Get("Location") != "/studio?view=requests" {
		t.Fatalf("legacy link %d %s", w.Code, w.Header().Get("Location"))
	}
}
