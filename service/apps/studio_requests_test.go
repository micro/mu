package apps

import (
	"mu/internal/auth"
	"mu/internal/userdb"
	"net/http"
	"net/http/httptest"
	"strings"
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

func TestStudioRequestsLegacyDBModeration(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	auth.SetAccountForTest(&auth.Account{ID: "muted-sdk", Approved: true, Banned: true})
	defer auth.RemoveAccountForTest("muted-sdk")
	a, err := userdb.Create(StudioRequestsNamespace, "other", "posts", map[string]interface{}{"title": "VISIBLE-SDK"}, true)
	if err != nil {
		t.Fatal(err)
	}
	b, err := userdb.Create(StudioRequestsNamespace, "muted-sdk", "posts", map[string]interface{}{"title": "MUTED-SDK"}, true)
	if err != nil {
		t.Fatal(err)
	}
	dispatch := func(caller, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/apps/requests/sdk/db", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		dbDispatch(w, r, StudioRequestsNamespace, caller)
		return w
	}
	for _, viewer := range []string{"", "other"} {
		w := dispatch(viewer, `{"op":"list","collection":"posts","scope":"public","order":"desc","limit":1}`)
		if w.Code != 200 || strings.Contains(w.Body.String(), b.ID) || !strings.Contains(w.Body.String(), a.ID) {
			t.Fatalf("muted record leaked or crowded SDK list: %d %s", w.Code, w.Body.String())
		}
		w = dispatch(viewer, `{"op":"get","collection":"posts","id":"`+b.ID+`"}`)
		if w.Code != 404 {
			t.Fatalf("muted record exposed via SDK get: %d", w.Code)
		}
	}
	w := dispatch("muted-sdk", `{"op":"get","collection":"posts","id":"`+b.ID+`"}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), b.ID) {
		t.Fatal("muted author cannot see own SDK record")
	}
}
