package home

import (
	"encoding/json"
	"mu/internal/auth"
	"mu/internal/notes"
	"mu/internal/service"
	"mu/service/apps"
	"mu/service/images"
	"mu/service/markets"
	"mu/service/prayer"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestHomeShowsPinsAndConversationsAndFeedIncludesPrayer(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, spec := range []service.Spec{images.Spec, prayer.Spec, apps.Spec, markets.Spec} {
		name := spec.Name
		card := service.Glance(func() string { return "public test update" })
		if name == "markets" {
			card = service.Glance(func() string { return "cached quote" }).Cached()
		}
		if name == "prayer" {
			card = service.Personal(func(v service.Viewer) string { return "private test context" })
		}
		spec.Card = card
		if err := service.Register(spec); err != nil {
			t.Fatal(err)
		}
	}
	acc := &auth.Account{ID: "home-view-owner", Approved: true, Pinned: []string{"images", "prayer", "apps"}}
	auth.SetAccountForTest(acc)
	defer auth.RemoveAccountForTest(acc.ID)
	sess, _ := auth.CreateSession(acc.ID)
	overviewCache.Lock()
	overviewCache.values[acc.ID] = overviewSnapshot{key: overviewKey(acc), at: time.Now(), cards: map[string]string{"images": "public test update", "prayer": "private test context"}}
	overviewCache.Unlock()
	for _, feed := range []bool{false, true} {
		for _, fragment := range []bool{false, true} {
			path := "/home"
			if feed {
				path += "?view=feed"
			}
			r := httptest.NewRequest("GET", path, nil)
			r.AddCookie(&http.Cookie{Name: "session", Value: sess.Token})
			if fragment {
				r.Header.Set("Accept", "application/json")
			}
			w := httptest.NewRecorder()
			Handler(w, r)
			if feed && !strings.Contains(w.Body.String(), "cached quote") {
				t.Fatal("missing quote on first response")
			}
			body := w.Body.String()
			if w.Code != 200 {
				t.Fatal(w.Code)
			}
			if fragment {
				var data struct {
					HTML string `json:"html"`
				}
				if err := json.Unmarshal(w.Body.Bytes(), &data); err != nil {
					t.Fatal(err)
				}
				body = data.HTML
			}
			if strings.Contains(body, `id="home-groups"`) || strings.Contains(body, `href="/groups?new=1"`) {
				t.Fatalf("static groups card must not appear on Home: feed=%v fragment=%v", feed, fragment)
			}
			if strings.Contains(body, "private test context") != feed || strings.Contains(body, "public test update") != feed {
				t.Fatalf("mixed views: feed=%v fragment=%v", feed, fragment)
			}
			if !feed && fragment && (!strings.Contains(body, `id="home-agents"`) || !strings.Contains(body, `href="/agents"`) || !strings.Contains(body, `aria-label="Services"`) || !strings.Contains(body, `id="home-services" class="section-card"`) || !strings.Contains(body, `href="/apps"`)) {
				t.Fatal("Agents or pinned apps missing")
			}
			if !feed && fragment && !strings.Contains(body, `id="home-scheduled-card"`) {
				t.Fatal("Scheduled card missing")
			}
			if feed && strings.Contains(body, `data-path="/agent/micro"`) {
				t.Fatal("feed contains composer")
			}
		}
	}
}

func TestLibraryRequiresAccountAndKeepsNotesPrivate(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	owner := "library-owner"
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true, Admin: true})
	defer auth.RemoveAccountForTest(owner)
	notes.Add(owner, "My library note", "A useful reminder")
	notes.Add("library-other", "Foreign secret", "Private to someone else")
	sess, _ := auth.CreateSession(owner)
	r := httptest.NewRequest("GET", "/home/library?type=note", nil)
	r.AddCookie(&http.Cookie{Name: "session", Value: sess.Token})
	w := httptest.NewRecorder()
	LibraryHandler(w, r)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "My library note") || strings.Contains(w.Body.String(), "Foreign secret") {
		t.Fatal("incorrect library ownership")
	}
	for _, tc := range []struct {
		filter string
		links  []string
	}{
		{"", nil},
		{"note", []string{"/notes", "/notes?new=1"}},
		{"document", []string{"/docs", "/docs?new=1"}},
		{"file", []string{"/files", "/files?import=1"}},
		{"app", []string{"/apps/generate", "/apps?view=mine"}},
	} {
		r := httptest.NewRequest("GET", "/home/library?type="+tc.filter, nil)
		r.AddCookie(&http.Cookie{Name: "session", Value: sess.Token})
		w := httptest.NewRecorder()
		LibraryHandler(w, r)
		for _, link := range tc.links {
			if w.Code != 200 || !strings.Contains(w.Body.String(), `href="`+link+`"`) {
				t.Errorf("%s: missing %s", tc.filter, link)
			}
		}
		for _, unexpected := range []string{"Open Notes", "Open Docs", "Open Files", "Manage apps", "Open Apps", "New app", "New note", "New doc", "Upload file"} {
			if tc.filter == "" && strings.Contains(w.Body.String(), ">"+unexpected+"</a>") {
				t.Fatalf("All duplicates a filtered action: %s", unexpected)
			}
		}
		if strings.Contains(w.Body.String(), "Your workspace is asleep") || strings.Contains(w.Body.String(), "Foreign secret") || strings.Contains(w.Body.String(), "Manage apps") {
			t.Fatal("unexpected Library content")
		}
	}

	w = httptest.NewRecorder()
	LibraryHandler(w, httptest.NewRequest("GET", "/home/library", nil))
	if w.Code != 303 {
		t.Fatal("library requires login")
	}
	r = httptest.NewRequest("POST", "/home/library", strings.NewReader("action=file&name=test"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.AddCookie(&http.Cookie{Name: "session", Value: sess.Token})
	w = httptest.NewRecorder()
	LibraryHandler(w, r)
	if w.Code != 403 {
		t.Fatal("file preview requires CSRF")
	}
}

func TestNoEmptyServiceCard(t *testing.T) {
	if got := pinnedServices(&auth.Account{Pinned: []string{}}); got != "" {
		t.Fatalf("unexpected unpinned services: %s", got)
	}
}
