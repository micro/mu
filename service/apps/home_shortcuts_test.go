package apps

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"mu/internal/auth"
)

func TestHomeShortcutIsIdempotentAndRespectsAvailability(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const author, reader, other = "shortcut-author", "shortcut-reader", "shortcut-other"
	for _, id := range []string{author, reader, other} {
		auth.SetAccountForTest(&auth.Account{ID: id, Name: id, Approved: true})
		defer auth.RemoveAccountForTest(id)
	}
	a, err := CreateApp(author, "Free list", "home-free-list", "", "", "<p>List</p>", "", 0, true)
	if err != nil {
		t.Fatal(err)
	}
	paid, err := CreateApp(author, "Paid list", "home-paid-list", "", "", "<p>List</p>", "", 1, true)
	if err != nil {
		t.Fatal(err)
	}
	sess, err := auth.CreateSession(reader)
	if err != nil {
		t.Fatal(err)
	}
	defer auth.EndSession(sess.Token)
	request := func(slug, action string, cookie, csrf bool, want int) {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, "/apps/"+slug+"/home", strings.NewReader("shortcut="+action))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if cookie {
			r.AddCookie(&http.Cookie{Name: "session", Value: sess.Token})
		}
		if csrf {
			r.Header.Set("X-CSRF-Token", auth.CSRFToken(r))
		}
		w := httptest.NewRecorder()
		Handler(w, r)
		if w.Code != want {
			t.Fatalf("%s got %d, want %d", action, w.Code, want)
		}
	}
	request(a.Slug, "add", false, false, 401)
	request(a.Slug, "add", true, false, 403)
	request(paid.Slug, "add", true, true, 404)
	request(a.Slug, "add", true, true, 303)
	request(a.Slug, "add", true, true, 303)
	got, err := HomeShortcuts(reader)
	if err != nil || len(got) != 1 || got[0].ID != a.ID {
		t.Fatalf("expected one reference: %+v, %v", got, err)
	}
	if got, err := HomeShortcuts(other); err != nil || len(got) != 0 {
		t.Fatalf("another account's shortcuts: %+v, %v", got, err)
	}
	mutex.Lock()
	a.Public = false
	mutex.Unlock()
	if got, err := HomeShortcuts(reader); err != nil || len(got) != 0 {
		t.Fatalf("an unavailable app remained on Home: %+v, %v", got, err)
	}
	request(a.Slug, "add", true, true, 404)
}

func TestAppNavigationDoesNotDependOnShortcutEligibility(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "navigation-owner"
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true})
	defer auth.RemoveAccountForTest(owner)
	if _, err := CreateApp(owner, "Navigation", "navigation-test", "", "", "<p>App</p>", "", 0, true); err != nil {
		t.Fatal(err)
	}
	for _, viewer := range []string{"", owner, "navigation-visitor"} {
		body := appNavigation(httptest.NewRequest(http.MethodGet, "/apps/navigation-test", nil), "navigation-test", viewer, "Notes & <lists>", "", "")
		if !strings.Contains(body, `href="/apps">Apps</a></div><span class="record-title truncate" role="heading" aria-level="1">Notes &amp; &lt;lists&gt;</span>`) {
			t.Fatalf("%q has no Apps navigation", viewer)
		}
		if (viewer != "") != strings.Contains(body, `name="shortcut"`) {
			t.Fatalf("unexpected shortcut control for %q", viewer)
		}
	}
}

func TestHomeStartsWithAvailableCuratedReferencesUntilCustomised(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const reader, other = "starter-reader", "starter-other"
	// Do not depend on catalogue downloads or leave fixture apps in the
	// package-global registry for unrelated tests.
	fixtures := []*App{
		{ID: "starter-shop", Slug: "shopping-list", Name: "Shopping List", AuthorID: auth.OperatorID, Public: true},
		{ID: "starter-duplicate", Slug: "xyz-shopping-list", Name: "Shopping List", AuthorID: auth.OperatorID, Public: true},
		{ID: "starter-whiteboard", Slug: "whiteboard", Name: "Whiteboard", AuthorID: "asim", Public: true},
		{ID: "starter-private", Slug: "meal-planner", AuthorID: auth.OperatorID},
		{ID: "starter-paid", Slug: "kanban", AuthorID: auth.OperatorID, Public: true, Price: 5},
		{ID: "starter-untrusted", Slug: "pdf-editor", AuthorID: "stranger", Public: true},
		{ID: "starter-unlisted", Slug: "focus-timer", AuthorID: auth.OperatorID, Public: true, Unlisted: true},
	}
	previous := map[string]*App{}
	mutex.Lock()
	for _, fixture := range fixtures {
		previous[fixture.Slug] = apps[fixture.Slug]
		apps[fixture.Slug] = fixture
	}
	mutex.Unlock()
	t.Cleanup(func() {
		mutex.Lock()
		defer mutex.Unlock()
		for _, fixture := range fixtures {
			if old := previous[fixture.Slug]; old != nil {
				apps[fixture.Slug] = old
			} else {
				delete(apps, fixture.Slug)
			}
		}
	})
	ids, err := readHomeShortcuts(reader)
	if err != nil || strings.Join(ids, ",") != "starter-shop,starter-whiteboard" {
		t.Fatalf("unexpected starter shortcuts: %v, %v", ids, err)
	}
	for _, id := range ids {
		if err := setHomeShortcut(reader, id, false); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := HomeShortcuts(reader); err != nil || len(got) != 0 {
		t.Fatalf("removed starters came back: %v, %v", got, err)
	}
	if got, err := HomeShortcuts(other); err != nil || len(got) != 2 {
		t.Fatalf("another account lost its starter apps: %v, %v", got, err)
	}
}
