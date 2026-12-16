package apps

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOptionalAppLinks(t *testing.T) {
	a := deviceFixture(t)
	a.PublicSlug = "lesson-alias"
	lookup := func(slug string) string {
		t.Helper()
		w := httptest.NewRecorder()
		Handler(w, httptest.NewRequest("GET", "/apps/-/resolve?slug="+slug, nil))
		if w.Code != 200 || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
			t.Fatal(w.Result())
		}
		return strings.TrimSpace(w.Body.String())
	}
	for _, slug := range []string{a.Slug, a.PublicSlug} {
		if got := lookup(slug); got != `{"slug":"lesson-alias","url":"/apps/lesson-alias"}` {
			t.Fatal(got)
		}
	}
	for _, slug := range []string{"missing-app", "../admin", "https://example.org", "lesson-alias%3Fraw%3D1"} {
		if lookup(slug) != "null" {
			t.Fatal(slug)
		}
	}
	a.Price = 10
	if lookup(a.Slug) != "null" {
		t.Fatal("paid")
	}
	a.Price = 0
	a.Public = false
	if lookup(a.PublicSlug) != "null" {
		t.Fatal("private")
	}
	a.Unlisted = true
	if lookup(a.Slug) != "null" {
		t.Fatal("unlisted")
	}
}
