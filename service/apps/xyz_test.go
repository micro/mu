package apps

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"mu/internal/auth"
	"mu/internal/data"
)

func isolateXYZStore(t *testing.T) func() {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	mutex.Lock()
	original := apps
	apps = map[string]*App{}
	mutex.Unlock()
	t.Cleanup(func() {
		mutex.Lock()
		defer mutex.Unlock()
		apps = original
	})
	return func() {
		mutex.Lock()
		defer mutex.Unlock()
		apps = map[string]*App{}
	}
}

func TestXYZDefaultAppsCanBeOpenedAndKeptOnHome(t *testing.T) {
	restart := isolateXYZStore(t)
	loadApps()
	for _, slug := range []string{xyzShopping, "xyz-pattern-play", "xyz-quiet-time"} {
		if a := GetApp(slug); a == nil || !a.Public || a.Official || a.Price != 0 || len(a.HTML) == 0 {
			t.Fatalf("missing openable catalog app %s: %+v", slug, a)
		}
	}
	if name, slug := RecommendedHomeApp(); name != "Shopping List" || slug != xyzShopping {
		t.Fatalf("wrong first app: %q, %q", name, slug)
	}
	const member, other = "xyz-test-reader", "xyz-test-other"
	for _, id := range []string{member, other} {
		auth.SetAccountForTest(&auth.Account{ID: id, Name: id, Approved: true})
		defer auth.RemoveAccountForTest(id)
	}
	memberSession, err := auth.CreateSession(member)
	if err != nil {
		t.Fatal(err)
	}
	defer auth.EndSession(memberSession.Token)
	otherSession, err := auth.CreateSession(other)
	if err != nil {
		t.Fatal(err)
	}
	defer auth.EndSession(otherSession.Token)
	path := "/apps/" + xyzShopping
	request := func(method, path, token, contentType, body string, status int) string {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if token != "" {
			r.AddCookie(&http.Cookie{Name: "session", Value: token})
			r.Header.Set("X-CSRF-Token", auth.CSRFToken(r))
		}
		if contentType != "" {
			r.Header.Set("Content-Type", contentType)
		}
		w := httptest.NewRecorder()
		Handler(w, r)
		if w.Code != status {
			t.Fatalf("%s %s returned %d, want %d", method, path, w.Code, status)
		}
		return w.Body.String()
	}
	if directory := request("GET", "/apps", "", "", "", 200); !strings.Contains(directory, path) {
		t.Fatal("catalog app not visible in ordinary Apps directory")
	}
	if page := request("GET", path, memberSession.Token, "", "", 200); !strings.Contains(page, "Add to Home") {
		t.Fatal("ordinary viewer cannot add catalog app to Home")
	}
	request("POST", path+"/home", memberSession.Token, "application/x-www-form-urlencoded", "shortcut=add", 303)
	list, err := json.Marshal(`[{"text":"Milk","done":false}]`)
	if err != nil {
		t.Fatal(err)
	}
	request("POST", path+"/sdk/store", memberSession.Token, "application/json", `{"op":"set","key":"micro-shopping-list","value":`+string(list)+`}`, 200)

	// Simulate starting a new process with the same app and account stores.
	restart()
	loadApps()
	got, err := HomeShortcuts(member)
	if err != nil || len(got) != 1 || got[0].ID != xyzID(xyzShopping) {
		t.Fatalf("shortcut absent after restart: %+v, %v", got, err)
	}
	if got, err := HomeShortcuts(other); err != nil || len(got) != 0 {
		t.Fatalf("another member received the shortcut: %+v, %v", got, err)
	}
	if raw := request("GET", path+"?raw=1", memberSession.Token, "", "", 200); !strings.Contains(raw, "Milk") {
		t.Fatal("saved list unavailable after restart")
	}
	if raw := request("GET", path+"?raw=1", otherSession.Token, "", "", 200); strings.Contains(raw, "Milk") {
		t.Fatal("saved list leaked to another account")
	}
	request("POST", path+"/home", memberSession.Token, "application/x-www-form-urlencoded", "shortcut=remove", 303)
	if raw := request("GET", path+"?raw=1", memberSession.Token, "", "", 200); !strings.Contains(raw, "Milk") {
		t.Fatal("removing the shortcut erased the list")
	}
}

func TestXYZDefaultsDoNotChangeAnExistingAppStore(t *testing.T) {
	restart := isolateXYZStore(t)
	existing := &App{Slug: "shopping-list", ID: "existing-list", AuthorID: "existing-owner", HTML: "<p>Existing list</p>"}
	if err := data.SaveJSON("apps.json", []*App{existing}); err != nil {
		t.Fatal(err)
	}
	loadApps()
	if got, seeded := GetApp(existing.Slug), GetApp(xyzShopping); got == nil || got.ID != existing.ID || got.HTML != existing.HTML || seeded != nil {
		t.Fatal("existing app store was modified")
	}

	restart()
	if err := data.SaveFile("apps.json", "[]"); err != nil {
		t.Fatal(err)
	}
	loadApps()
	if a := GetApp(xyzShopping); a != nil {
		t.Fatal("catalog reappeared after all apps were removed")
	}

	if err := data.SaveFile("apps.json", "{bad json"); err != nil {
		t.Fatal(err)
	}
	loadApps()
	b, err := data.LoadFile("apps.json")
	if err != nil || string(b) != "{bad json" {
		t.Fatalf("unreadable store was overwritten: %q, %v", b, err)
	}
}
