package apps

import (
	"encoding/json"
	"fmt"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"mu/internal/auth"
)

func deviceFixture(t *testing.T) *App {
	t.Helper()
	a := &App{ID: "lesson-123", Slug: "learning-companion", Name: "Learning Companion", Public: true,
		AuthorID: "device-test", HTML: "<p>Practice number bonds</p>"}
	mutex.Lock()
	old := apps[a.Slug]
	apps[a.Slug] = a
	mutex.Unlock()
	t.Cleanup(func() {
		mutex.Lock()
		defer mutex.Unlock()
		if old == nil {
			delete(apps, a.Slug)
		} else {
			apps[a.Slug] = old
		}
	})
	return a
}

func TestDeviceApp(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a := deviceFixture(t)
	get := func(path string, status int) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		Handler(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != status {
			t.Fatalf("%s: got %d, want %d", path, w.Code, status)
		}
		return w
	}
	const base = "/apps/learning-companion"
	const manifest = base + "/manifest.webmanifest"
	w := get(manifest, 200)
	var m struct {
		ID, Scope, Name, Display string
		Start                    string `json:"start_url"`
		Icons                    []struct{ Src, Sizes string }
	}
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		t.Fatal(err)
	}
	if w.Header().Get("Content-Type") != "application/manifest+json" || m.Name != a.Name || m.Display != "standalone" ||
		m.Start != base+"/?launch="+a.ID || m.ID != m.Start || m.Scope != base+"/" || len(m.Icons) != 2 {
		t.Fatal(m)
	}
	for i, size := range []int{192, 512} {
		icon := get(m.Icons[i].Src, 200)
		cfg, err := png.DecodeConfig(icon.Body)
		if err != nil || cfg.Width != size || cfg.Height != size || m.Icons[i].Sizes != fmt.Sprintf("%dx%d", size, size) {
			t.Fatal("incorrect install icon", cfg, err)
		}
	}
	if a.Installs != 0 {
		t.Fatal("asset discovery counted as an app launch")
	}
	for _, path := range []string{base, m.Start} {
		body := get(path, 200).Body.String()
		for _, want := range []string{`rel="manifest" href="` + manifest, `rel="canonical" href="` + base + `"`, `id="device-share"`, `src="` + base + `?raw=1"`, `sandbox="allow-scripts`} {
			if !strings.Contains(body, want) {
				t.Fatalf("%s missing %q", path, want)
			}
		}
	}
	raw := get(base+"?raw=1", 200)
	if !strings.Contains(raw.Header().Get("Content-Security-Policy"), "sandbox") || strings.Contains(raw.Body.String(), manifest) {
		t.Fatal("install UI escaped into app code")
	}
	if !strings.Contains(get("/apps", 200).Body.String(), `<install manifest="`+manifest+`"`) {
		t.Fatal("missing directory install control")
	}
	get(base+"/?launch=replaced", 404)
	for _, tc := range []struct {
		change       func(*App)
		launchStatus int
	}{
		{func(a *App) { a.Price = 1 }, 404},
		{func(a *App) { a.Public = false }, 404},
		{func(a *App) { a.Public, a.Unlisted = false, true }, 200},
	} {
		mutex.Lock()
		copy := *a
		tc.change(&copy)
		apps[a.Slug] = &copy
		mutex.Unlock()
		get(manifest, 404)
		get(m.Icons[0].Src, 404)
		get(m.Start, tc.launchStatus)
		if deviceInstall(&copy) != "" {
			t.Fatal("ineligible app offered for installation")
		}
	}
}

func TestAppOwnerEditHeader(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a := deviceFixture(t)
	for _, id := range []string{a.AuthorID, "other-viewer"} {
		auth.SetAccountForTest(&auth.Account{ID: id, Approved: true})
		defer auth.RemoveAccountForTest(id)
		session, err := auth.CreateSession(id)
		if err != nil {
			t.Fatal(err)
		}
		defer auth.EndSession(session.Token)
		for _, query := range []string{"", "?widget=1", "?raw=1"} {
			request := httptest.NewRequest("GET", "/apps/"+a.Slug+query, nil)
			request.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
			w := httptest.NewRecorder()
			Handler(w, request)
			got := strings.Contains(w.Body.String(), `href="/apps/`+a.Slug+`/edit">Edit</a>`)
			if got != (id == a.AuthorID && query == "") {
				t.Errorf("%s %s: Edit=%v", id, query, got)
			}
		}
	}
}
