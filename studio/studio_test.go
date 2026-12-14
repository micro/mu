package studio

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"mu/internal/auth"
)

func TestStudioUsesPrivateAppBuilder(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "studio-owner"
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true})
	defer auth.RemoveAccountForTest(owner)
	r := httptest.NewRequest("GET", "/studio", nil)
	w := httptest.NewRecorder()
	Handler(w, r)
	if w.Code == http.StatusOK || !strings.Contains(w.Header().Get("Location"), "/login") {
		t.Fatal("Studio must require sign-in")
	}
	sess, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	r = httptest.NewRequest("GET", "/studio", nil)
	r.AddCookie(&http.Cookie{Name: "session", Value: sess.Token})
	w = httptest.NewRecorder()
	Handler(w, r)
	body := w.Body.String()
	if w.Code != http.StatusOK || strings.Contains(body, `href="/apps/new"`) {
		t.Fatal("expected a regular user's Studio page")
	}
	for _, want := range []string{`action="/apps/generate"`, `name="request_key"`, `name="description"`, "credits per build", `href="/agent/new"`, `href="/studio" aria-current="page"`} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %s", want)
		}
	}
}
