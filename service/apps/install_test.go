package apps

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"mu/internal/auth"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestInstallationBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name        string
		admin, csrf bool
		want        int
	}{
		{"owner", true, true, 303}, {"member", false, true, 403}, {"csrf", true, false, 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := "install_test_" + tc.name
			if err := auth.Create(&auth.Account{ID: id, Name: id, Admin: tc.admin}); err != nil {
				t.Fatal(err)
			}
			session, err := auth.CreateSession(id)
			if err != nil {
				t.Fatal(err)
			}
			var b bytes.Buffer
			form := multipart.NewWriter(&b)
			f, err := form.CreateFormFile("package", "test.json")
			if err != nil {
				t.Fatal(err)
			}
			json.NewEncoder(f).Encode(CreateRequest{Name: "Installed test", Slug: "installed-test-" + tc.name, HTML: "<h1>Local app</h1>", Public: true, Price: 99})
			form.WriteField("confirm", "yes")
			form.Close()
			r := httptest.NewRequest("POST", "/apps/-/install", &b)
			r.Header.Set("Content-Type", form.FormDataContentType())
			r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
			if tc.csrf {
				r.Header.Set("X-CSRF-Token", auth.CSRFToken(r))
			}
			w := httptest.NewRecorder()
			Handler(w, r)
			if w.Code != tc.want {
				t.Fatalf("status %d: %s", w.Code, w.Body.String())
			}
			if tc.want == 303 {
				a := GetApp(strings.TrimPrefix(w.Header().Get("Location"), "/apps/"))
				if a == nil || a.AuthorID != id || a.Public || a.Unlisted || a.Price != 0 {
					t.Fatalf("wrong ownership/visibility: %+v", a)
				}
			}
		})
	}
}

func TestInstallationRejectsMalformedPackages(t *testing.T) {
	for _, body := range []string{`{}`, `{"name":"A","html":"<p>x</p>","author_id":"someone"}`, `{"name":"A","html":"<p>x</p>"}{}`, `not json`} {
		if _, err := readInstallation(strings.NewReader(body)); err == nil {
			t.Fatalf("accepted %s", body)
		}
	}
	payload, _ := json.Marshal(CreateRequest{Name: "Big", HTML: strings.Repeat("x", MaxHTMLSize+1)})
	if _, err := readInstallation(bytes.NewReader(payload)); err == nil {
		t.Fatal("accepted oversized HTML")
	}
}

func TestConcurrentInstallationsDoNotReplaceApps(t *testing.T) {
	const owner = "concurrent_installer"
	if err := auth.Create(&auth.Account{ID: owner, Name: "Installer"}); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	slugs := make(chan string, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			a, err := CreateApp(owner, "Concurrent", "concurrent-install", "", "", "<p>Local</p>", "", 0, false)
			if err != nil {
				t.Error(err)
				return
			}
			slugs <- a.Slug
		}()
	}
	wg.Wait()
	close(slugs)
	seen := map[string]bool{}
	for slug := range slugs {
		if seen[slug] {
			t.Fatalf("app replaced: %s", slug)
		}
		seen[slug] = true
	}
	if len(seen) != 8 {
		t.Fatalf("created %d apps", len(seen))
	}
}

func TestGenerateFormDoesNotStartBuild(t *testing.T) {
	const id = "generate_form_test"
	auth.SetAccountForTest(&auth.Account{ID: id, Approved: true})
	defer auth.RemoveAccountForTest(id)
	session, err := auth.CreateSession(id)
	if err != nil {
		t.Fatal(err)
	}
	defer auth.EndSession(session.Token)
	r := httptest.NewRequest("GET", "/apps/generate", nil)
	r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
	w := httptest.NewRecorder()
	handleMicroGenerate(w, r)
	if w.Code != 200 {
		t.Fatalf("status %d", w.Code)
	}
	for _, want := range []string{`name="description"`, `name="_csrf"`, `name="request_key"`, `Generate app`} {
		if !strings.Contains(w.Body.String(), want) {
			t.Fatalf("missing %s", want)
		}
	}
	buildMu.Lock()
	defer buildMu.Unlock()
	for _, j := range buildJobs {
		if j.Account == id {
			t.Fatal("GET started a build")
		}
	}
}
