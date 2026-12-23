package apps

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"mu/internal/auth"
)

func TestMyAppsKeepsOwnershipSeparateFromPinsAndCatalogue(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner, member = "mine-operator-fixture", "mine-member-fixture"
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true, Admin: true})
	auth.SetAccountForTest(&auth.Account{ID: member, Approved: true})
	defer auth.RemoveAccountForTest(owner)
	defer auth.RemoveAccountForTest(member)
	private, err := CreateApp(owner, "Owned checklist", "mine-owned-checklist", "", "", "<p>List</p>", "", 0, false)
	if err != nil {
		t.Fatal(err)
	}
	shared, err := CreateApp(member, "Shared timer", "mine-other-timer", "", "", "<p>Timer</p>", "", 0, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := setHomeShortcut(owner, shared.ID, true); err != nil {
		t.Fatal(err)
	}
	request := func(account, path string) *httptest.ResponseRecorder {
		t.Helper()
		sess, err := auth.CreateSession(account)
		if err != nil {
			t.Fatal(err)
		}
		defer auth.EndSession(sess.Token)
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.AddCookie(&http.Cookie{Name: "session", Value: sess.Token})
		w := httptest.NewRecorder()
		Handler(w, r)
		return w
	}
	for account, target := range map[string]string{owner: "/apps/new", member: "/studio?view=new-app"} {
		for _, path := range []string{"/apps", "/apps?view=mine"} {
			page := request(account, path)
			html := page.Body.String()
			if page.Code != 200 || !strings.Contains(html, `href="`+target+`"`) || !strings.Contains(html, ">New app</a>") ||
				strings.Contains(html, "/apps/-/catalog") || strings.Contains(html, "/apps/-/updates") {
				t.Fatalf("unexpected creation or management controls for %s on %s", account, path)
			}
		}
	}
	w := request(owner, "/apps?view=mine")
	body := w.Body.String()
	if w.Code != 200 || !strings.Contains(body, private.Slug+"/icon.svg") ||
		!strings.Contains(body, `href="/apps/new"`) || !strings.Contains(body, `href="/apps/-/install"`) || !strings.Contains(body, `data-home-shortcut-form`) ||
		strings.Contains(body, shared.Slug+"/icon.svg") {
		t.Fatal("My apps must list ownership, not pins or catalogue membership")
	}
	w = request(member, "/apps?view=mine")
	body = w.Body.String()
	if w.Code != 200 || !strings.Contains(body, shared.Slug+"/icon.svg") ||
		strings.Contains(body, private.Slug+"/icon.svg") || strings.Contains(body, `href="/apps/new"`) ||
		strings.Contains(body, `href="/apps/-/install"`) {
		t.Fatal("My apps must preserve account and authoring boundaries")
	}
	w = request(owner, "/apps/new")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `href="/apps?view=mine"`) ||
		strings.Contains(w.Body.String(), `href="/studio?view=apps"`) {
		t.Fatal("manual creation should return to Apps")
	}
	if w = request(member, "/apps/new"); w.Code != http.StatusForbidden {
		t.Fatalf("manual authoring permission changed: %d", w.Code)
	}
}
