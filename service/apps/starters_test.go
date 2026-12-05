package apps

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"mu/internal/auth"
)

func TestStarterPackagesUseExistingValidation(t *testing.T) {
	for _, slug := range starterSlugs {
		spec, ok := starterPackage(slug)
		if !ok || spec.Slug != slug || spec.Public || !spec.Private || spec.Price != 0 {
			t.Fatalf("invalid starter %q", slug)
		}
		if issues := runtimeIssues(spec.HTML); len(issues) > 0 {
			t.Fatalf("%s: %v", slug, issues)
		}
	}
}

func TestStarterInstallationBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name, method, slug string
		admin, csrf        bool
		want               int
	}{
		{"confirm", "GET", "pattern-play", true, false, 200},
		{"install", "POST", "pattern-play", true, true, 303},
		{"member", "POST", "pattern-play", false, true, 403},
		{"csrf", "POST", "pattern-play", true, false, 403},
		{"unknown", "POST", "not-an-app", true, true, 404},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := "starter-test-" + tc.name
			auth.SetAccountForTest(&auth.Account{ID: id, Name: id, Admin: tc.admin, Approved: true})
			defer auth.RemoveAccountForTest(id)
			session, err := auth.CreateSession(id)
			if err != nil {
				t.Fatal(err)
			}
			defer auth.EndSession(session.Token)
			r := httptest.NewRequest(tc.method, starterPath+tc.slug, nil)
			r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
			if tc.csrf {
				r.Header.Set("X-CSRF-Token", auth.CSRFToken(r))
			}
			w := httptest.NewRecorder()
			Handler(w, r)
			if w.Code != tc.want {
				t.Fatalf("status %d: %s", w.Code, w.Body.String())
			}
			if tc.method == "GET" && (!strings.Contains(w.Body.String(), "Install private copy") || !strings.Contains(w.Body.String(), "Pattern Play")) {
				t.Fatal("confirmation does not describe the app")
			}
			if tc.want == 303 {
				slug := strings.TrimPrefix(w.Header().Get("Location"), "/apps/")
				a := GetApp(slug)
				if a == nil || a.AuthorID != id || a.Public || a.Unlisted || a.Price != 0 {
					t.Fatalf("wrong installation ownership/visibility for %q", slug)
				}
				guest := httptest.NewRecorder()
				Handler(guest, httptest.NewRequest(http.MethodGet, "/apps/"+slug, nil))
				if guest.Code != 404 {
					t.Fatalf("installed app publicly visible: %d", guest.Code)
				}
			}
		})
	}
}
