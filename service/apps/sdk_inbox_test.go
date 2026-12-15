package apps

import (
	"mu/internal/auth"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInboxPackage(t *testing.T) {
	root := os.Getenv("XYZ_CHECKOUT")
	if root == "" {
		t.Skip("set XYZ_CHECKOUT for Inbox Zero integration")
	}
	paths, _ := filepath.Glob(filepath.Join(root, "packages/inbox-zero-*.json"))
	var html string
	for _, path := range paths {
		data, _ := os.ReadFile(path)
		spec, err := readInstallation(strings.NewReader(string(data)))
		if err == nil {
			html = spec.HTML
		}
	}
	slug := "inbox-zero-2"
	a := &App{Slug: slug, HTML: html, Installation: &Installation{Catalog: defaultCatalogURL, Slug: "inbox-zero", Managed: true}}
	mutex.Lock()
	apps[slug] = a
	mutex.Unlock()
	defer func() { mutex.Lock(); delete(apps, slug); mutex.Unlock() }()
	if !inboxAllowed(slug) {
		t.Fatal("approved app rejected")
	}
	t.Setenv("HOME", t.TempDir())
	auth.SetAccountForTest(&auth.Account{ID: "zero-owner", Approved: true})
	defer auth.RemoveAccountForTest("zero-owner")
	s, err := auth.CreateSession("zero-owner")
	if err != nil {
		t.Fatal(err)
	}
	defer auth.EndSession(s.Token)
	check := func(session, token, mark bool, want int) {
		r := httptest.NewRequest("POST", "/apps/"+slug+"/sdk/unread", strings.NewReader(`{"all":true}`))
		r.Header.Set("Content-Type", "application/json")
		if session {
			r.AddCookie(&http.Cookie{Name: "session", Value: s.Token})
		}
		if token {
			r.Header.Set("X-CSRF-Token", auth.CSRFToken(r))
		}
		w := httptest.NewRecorder()
		handleSDKInbox(w, r, slug, mark)
		if w.Code != want {
			t.Fatalf("got %d want %d", w.Code, want)
		}
	}
	check(false, false, false, 401)
	check(true, false, false, 403)
	check(true, true, false, 200)
	check(true, true, true, 400)
	a.HTML += " "
	check(true, true, false, 403)
}
