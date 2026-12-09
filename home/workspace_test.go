package home

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"mu/internal/auth"
	"mu/internal/notes"
	"mu/service/apps"
)

func TestWorkspaceOnlyOffersOwnedFreeApps(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "home-workspace-owner"
	for _, id := range []string{owner, "someone-else"} {
		auth.SetAccountForTest(&auth.Account{ID: id, Name: id})
		defer auth.RemoveAccountForTest(id)
	}
	for _, a := range []struct {
		owner, slug, name string
		price             int
	}{
		{owner, "workspace-free", "<Maths>", 0},
		{"someone-else", "workspace-secret", "Private secret", 0},
		{owner, "workspace-paid", "Paid exercise", 100},
	} {
		if _, err := apps.CreateApp(a.owner, a.name, a.slug, "", "", "<p>Exercise</p>", "", a.price, false, ""); err != nil {
			t.Fatal(err)
		}
	}
	body := workspace(owner, "<form>Assistant</form>")
	for _, want := range []string{"workspace-free", "&lt;Maths&gt;", "<form>Assistant</form>", `<a href="/apps/workspace-free"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing %q", want)
		}
	}
	for _, secret := range []string{"workspace-secret", "Private secret", "workspace-paid", "<Maths>", "<iframe", "<dialog", "?widget=1"} {
		if strings.Contains(body, secret) {
			t.Fatalf("unexpected %q", secret)
		}
	}
	empty := workspace("workspace-empty-owner", "Assistant")
	if strings.Contains(empty, "workspace-free") || !strings.Contains(empty, ">Browse apps</a>") {
		t.Fatal("empty collection is not isolated")
	}
}

func TestWorkspaceSortsSavedShortcutsByDisplayedNameBeforeOwnedApps(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner, author = "workspace-sort-owner", "workspace-sort-author"
	for _, id := range []string{owner, author} {
		auth.SetAccountForTest(&auth.Account{ID: id, Name: id, Approved: true})
		defer auth.RemoveAccountForTest(id)
	}
	for _, a := range []struct {
		author, name, slug string
		public             bool
	}{
		{author, "alpha", "workspace-z-slug", true},
		{author, "Zebra", "workspace-a-slug", true},
		{owner, "Aardvark", "workspace-owned", false},
	} {
		if _, err := apps.CreateApp(a.author, a.name, a.slug, "", "", "<p>App</p>", "", 0, a.public); err != nil {
			t.Fatal(err)
		}
	}
	session, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	defer auth.EndSession(session.Token)
	for _, slug := range []string{"workspace-z-slug", "workspace-a-slug"} {
		r := httptest.NewRequest(http.MethodPost, "/apps/"+slug+"/home", strings.NewReader("shortcut=add"))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
		r.Header.Set("X-CSRF-Token", auth.CSRFToken(r))
		w := httptest.NewRecorder()
		apps.Handler(w, r)
		if w.Code != http.StatusSeeOther {
			t.Fatalf("adding %s to Home: got status %d", slug, w.Code)
		}
	}
	// Check the visible grid, not the separate template used for recent apps.
	grid, _, _ := strings.Cut(workspace(owner, ""), "<template")
	last := -1
	for _, slug := range []string{"workspace-z-slug", "workspace-a-slug", "workspace-owned"} {
		index := strings.Index(grid, `data-home-app="`+slug+`"`)
		if index <= last {
			t.Fatalf("app %s should appear after the previous app: index %d, previous %d", slug, index, last)
		}
		last = index
	}
}

func TestHomeDisplaysEveryExplicitPin(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner, author = "bounded-home-owner", "bounded-home-author"
	for _, id := range []string{owner, author} {
		auth.SetAccountForTest(&auth.Account{ID: id, Approved: true})
		defer auth.RemoveAccountForTest(id)
	}
	session, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	defer auth.EndSession(session.Token)
	for i := 0; i < 10; i++ {
		slug := fmt.Sprintf("bounded-home-%02d", i)
		if _, err := apps.CreateApp(owner, slug, slug, "", "", "<p>App</p>", "", 0, true); err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(http.MethodPost, "/apps/"+slug+"/home", strings.NewReader("shortcut=add"))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
		r.Header.Set("X-CSRF-Token", auth.CSRFToken(r))
		w := httptest.NewRecorder()
		apps.Handler(w, r)
		if w.Code != http.StatusSeeOther {
			t.Fatalf("add: %d", w.Code)
		}
	}
	body := workspace(owner, "")
	grid, _, _ := strings.Cut(body, "<template")
	if n := strings.Count(grid, `data-home-saved-app`); n != 10 {
		t.Fatalf("Home displayed %d pins, want 10", n)
	}
	saved, err := apps.HomeShortcuts(owner)
	if err != nil || len(saved) != 10 {
		t.Fatalf("display limit changed saved apps: %d, %v", len(saved), err)
	}
}

func TestEmptyHomeOffersFreePublicFamilyApps(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner, author = "home-family-viewer", "home-family-author"
	auth.SetAccountForTest(&auth.Account{ID: author, Approved: true})
	defer auth.RemoveAccountForTest(author)
	for _, fixture := range []struct {
		slug   string
		price  int
		public bool
	}{
		{"shopping-list", 0, true},
		{"meal-planner", 2, true},
		{"learning-companion", 0, false},
	} {
		if _, err := apps.CreateApp(author, fixture.slug, fixture.slug, "", "", "<p>App</p>", "", fixture.price, fixture.public); err != nil {
			t.Fatal(err)
		}
	}
	body := workspace(owner, "Ask Micro")
	if !strings.Contains(body, `href="/apps/shopping-list"`) ||
		strings.Contains(body, `href="/apps/meal-planner"`) ||
		strings.Contains(body, `href="/apps/learning-companion"`) {
		t.Fatal("starter suggestions must be free public apps")
	}
}

func TestHomeNotesArePrivateAndAppearAboveApps(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "home-notes-owner"
	notes.AddFrom(owner, "Older personal note", "An older note.", "")
	notes.AddFrom(owner, "Library books", "Bring them back on Saturday.", "")
	notes.AddFrom("home-notes-other", "Other account note", "Private note text", "")
	body := workspace(owner, "")
	note := strings.Index(body, "Library books")
	apps := strings.Index(body, `id="home-apps"`)
	if note < 0 || apps < note || !strings.Contains(body, "Bring them back on Saturday.") {
		t.Fatal("owner's note preview should appear above Apps")
	}
	if strings.Contains(body, "Older personal note") {
		t.Fatal("Home should only preview the latest note")
	}
	if strings.Contains(body, "Other account note") || strings.Contains(body, "Private note text") {
		t.Fatal("Home exposed another account's note")
	}
}
