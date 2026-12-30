package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"mu/internal/auth"
	"mu/internal/quota"
	"mu/internal/thread"
	"mu/service/apps"
	"mu/service/news"
	"mu/service/video"
)

func TestLandingHomeAndLegacyConversationRoutes(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	owner := "landing-route-owner"
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true})
	defer auth.RemoveAccountForTest(owner)
	session, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	th := thread.Open(owner, thread.WebClient, "legacy-root")
	foreign := thread.Open("another-owner", thread.WebClient, "foreign-root")
	for _, tc := range []struct {
		path     string
		signed   bool
		code     int
		location string
	}{
		{"/", false, 200, ""}, {"/", true, 303, "/home"},
		{"/?view=feed", true, 303, "/home?view=feed"}, {"/?view=feed", false, 200, ""},
		{"/?session=" + th.ID, true, 303, "/agent/micro?session=" + th.ID},
		{"/?continue=" + th.ID, true, 303, "/agent/micro?session=" + th.ID},
		{"/?session=" + foreign.ID, true, 404, ""},
	} {
		r := httptest.NewRequest("GET", tc.path, nil)
		if tc.signed {
			r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
		}
		w := httptest.NewRecorder()
		IndexHandler(w, r)
		if w.Code != tc.code || w.Header().Get("Location") != tc.location {
			t.Fatalf("%s: %d %q", tc.path, w.Code, w.Header().Get("Location"))
		}
		if !tc.signed && (!strings.Contains(w.Body.String(), `href="/signup">Signup</a>`) || !strings.Contains(w.Body.String(), `href="/about"`)) {
			t.Fatal("landing lacks signup or About navigation")
		}
	}
}

func TestPublicStartPageMatchesAcrossInstallations(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, tc := range []struct {
		domain, setting string
		demo            bool
	}{
		{"example.test", "", false},
		{"example.test", "true", true},
		{"micro.mu", "", true},
		{"micro.mu", "false", false},
	} {
		t.Run(tc.domain+"/"+tc.setting, func(t *testing.T) {
			t.Setenv("MU_DOMAIN", tc.domain)
			t.Setenv("MU_PUBLIC_DEMO", tc.setting)
			r := httptest.NewRequest(http.MethodGet, "https://"+tc.domain+"/", nil)
			w := httptest.NewRecorder()
			IndexHandler(w, r)
			body := w.Body.String()
			for _, want := range []string{`id="guest-home-title">Micro</h1>`, "Your personal AI workspace", `aria-label="Public Home"`, `id="guest-apps"`, `id="guest-services"`, `href="/signup">Signup</a>`, `href="/login">Login</a>`} {
				if !strings.Contains(body, want) {
					t.Fatalf("missing %s", want)
				}
			}
			if (strings.Contains(body, "data-demo-form") != tc.demo) || strings.Contains(body, "landing-preview") || strings.Contains(body, "Get started") || strings.Contains(body, `id="guest-weather"`) {
				t.Fatal("wrong assistant availability or promotional content")
			}
			if !tc.demo {
				// Host spoofing cannot enable an opt-in model on a self-host.
				post := httptest.NewRequest(http.MethodPost, "https://micro.mu/", strings.NewReader("{}"))
				out := httptest.NewRecorder()
				IndexHandler(out, post)
				if out.Code != http.StatusForbidden {
					t.Fatalf("disabled public demo POST: %d", out.Code)
				}
			}
		})
	}
}

func TestGuestServiceShortcuts(t *testing.T) {
	oldEnabled := quota.Enabled
	t.Cleanup(func() { quota.Enabled = oldEnabled })
	for _, tc := range []struct {
		name, key        string
		metered, weather bool
	}{
		{"free provider", "", true, true},
		{"unmetered instance", "test-key", false, true},
		{"metered provider", "test-key", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("GOOGLE_API_KEY", tc.key)
			quota.Enabled = func() bool { return tc.metered }
			body := guestServicesHTML()
			for _, path := range []string{"/news", "/video", "/web", "/markets", "/social", "/islam", "/maps", "/services"} {
				if !strings.Contains(body, `href="`+path+`"`) {
					t.Errorf("missing public shortcut %s", path)
				}
			}
			if strings.Count(body, "<a ") != 9 { // Eight shortcuts plus the directory link.
				t.Fatal("expected eight public services and one directory link")
			}
			paths := []string{"/islam", "/maps", "/markets", "/news", "/social", "/video"}
			if tc.weather {
				paths = append(paths, "/weather")
			} else {
				paths = append([]string{"/blog"}, paths...)
			}
			paths = append(paths, "/web")
			last := -1
			for _, path := range paths {
				pos := strings.Index(body, `href="`+path+`"`)
				if pos <= last {
					t.Errorf("service shortcut %s missing or out of alphabetical order", path)
				}
				last = pos
			}
			if strings.Contains(body, `href="/weather"`) != tc.weather {
				t.Fatalf("wrong guest Weather shortcut for %s", tc.name)
			}
			if strings.Contains(body, "Choose a location") {
				t.Fatal("guest services must not show an empty weather card")
			}
		})
	}
}

func TestPublicLandingAppJourney(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner, slug = "landing-app-author", "landing-test-shopping-list"
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true})
	defer auth.RemoveAccountForTest(owner)
	if _, err := apps.CreateApp(owner, "Shopping List", slug, "Keep a list for the shop.", "", "<h1>Shopping list ready</h1>", "", 0, true); err != nil {
		t.Fatal(err)
	}

	// Walk the served pages and app document without a sign-in cookie.
	for _, step := range []struct {
		path  string
		serve http.HandlerFunc
		want  string
	}{
		{"/", IndexHandler, `href="/signup"`},
		{"/apps", apps.Handler, `href="/apps/` + slug + `"`},
		{"/apps/" + slug, apps.Handler, `id="app-frame" data-src="/apps/` + slug + `?raw=1"`},
		{"/apps/" + slug + "?raw=1", apps.Handler, "<h1>Shopping list ready</h1>"},
	} {
		w := httptest.NewRecorder()
		step.serve(w, httptest.NewRequest(http.MethodGet, step.path, nil))
		if w.Code != http.StatusOK {
			t.Fatalf("%s: got %d, want 200 without a session (location %q)", step.path, w.Code, w.Header().Get("Location"))
		}
		if !strings.Contains(w.Body.String(), step.want) {
			t.Fatalf("%s: missing %q", step.path, step.want)
		}
	}
}

func TestRootProtocolDispatch(t *testing.T) {
	for _, tc := range []struct {
		method, protocol string
		code             int
	}{
		{"GET", "mucp/1", 200}, {"GET", "mucp/99", 400}, {"GET", "", 400},
		{"POST", "mucp/99", 400}, {"POST", "mucp/1", 401},
	} {
		r := httptest.NewRequest(tc.method, "/", strings.NewReader("{}"))
		r.Header.Set("Micro-Protocol", tc.protocol)
		r.Header.Set("Micro-Service", "assistant")
		r.Header.Set("Micro-Endpoint", "Assistant.ListAgents")
		r.Header.Set("Micro-Id", "root-request-12345678")
		r.Header.Set("Content-Type", "application/json")
		if !productClientRequest(r) {
			t.Fatal("root protocol missed credential normalization")
		}
		w := httptest.NewRecorder()
		IndexHandler(w, r)
		if w.Code != tc.code || !strings.Contains(w.Header().Get("Content-Type"), "application/json") || w.Header().Get("Location") != "" {
			t.Fatalf("%s %q: %d %s", tc.method, tc.protocol, w.Code, w.Body.String())
		}
	}
	r := httptest.NewRequest("POST", "/", strings.NewReader("{}"))
	r.Header.Set("Content-Type", "application/json")
	if productClientRequest(r) {
		t.Fatal("ordinary root POST gained protocol token access")
	}
}

func TestHostedWorkspaceEntryPoints(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	// Set the guest assistant policy independently of the public Host fixture.
	// Configuring the canonical hosted domain would also enable moderation for
	// newly submitted apps; this journey exercises the existing free catalogue.
	t.Setenv("MU_PUBLIC_DEMO", "true")
	const owner = "asim"
	const community = "public-hub-test-owner"
	auth.SetAccountForTest(&auth.Account{ID: community, Approved: true})
	defer auth.RemoveAccountForTest(community)
	if _, err := apps.CreateApp(community, "Calculator", "hub-community-fixture", "", "kids", "<p>App</p>", "", 0, true); err != nil {
		t.Fatal(err)
	}
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true})
	defer auth.RemoveAccountForTest(owner)
	for _, fixture := range []struct {
		slug, tags string
		price      int
		public     bool
	}{
		{"hub-free-fixture", "", 0, true}, {"hub-paid-fixture", "kids", 5, true}, {"hub-private-fixture", "kids", 0, false}, {"hub-kids-fixture", "kids", 0, true},
	} {
		name := fixture.slug
		if fixture.slug == "hub-free-fixture" {
			name = "Shopping List"
		}
		if _, err := apps.CreateApp(owner, name, fixture.slug, "", fixture.tags, "<p>App</p>", "", fixture.price, fixture.public); err != nil {
			t.Fatal(err)
		}
	}

	for _, tc := range []struct {
		path, accept, location string
		handler                http.HandlerFunc
		code                   int
	}{
		{"/", "text/html", "", IndexHandler, 200},
		{"/?view=kids", "text/html", "", IndexHandler, 200},
		{"/pricing", "text/html", "", PricingHandler, 200},
		{"/pricing", "application/json", "", PricingHandler, 200},
		{"/about", "text/html", "", AboutHandler, 200},
	} {
		req := httptest.NewRequest(http.MethodGet, "https://micro.mu"+tc.path, nil)
		req.Header.Set("Accept", tc.accept)
		w := httptest.NewRecorder()
		tc.handler(w, req)
		if w.Code != tc.code || w.Header().Get("Location") != tc.location {
			t.Fatalf("%s (%s): got %d %q", tc.path, tc.accept, w.Code, w.Header().Get("Location"))
		}
		if tc.path == "/" {
			body := w.Body.String()
			if !strings.Contains(body, `href="/login"`) || !strings.Contains(body, `href="/apps?pricing=free"`) || !strings.Contains(body, `href="/about"`) || strings.Contains(body, "heymicro.org") ||
				!strings.Contains(body, `href="/privacy"`) || !strings.Contains(body, `href="/status"`) || strings.Contains(body, `landing-introduction`) {
				t.Fatal("public app hub is missing app or sign-in navigation")
			}
			for _, control := range []string{`data-demo-form`, `id="guest-home-title">Micro`, `id="guest-apps"`, `href="/?view=feed"`, `id="guest-examples"`, `href="/about">About</a>`, `href="/privacy">Privacy</a>`, `href="/status">Status</a>`, `href="/signup">Signup</a>`} {
				if !strings.Contains(body, control) {
					t.Errorf("guest Home is missing %s", control)
				}
			}
			if !strings.Contains(body, `href="/apps/hub-free-fixture" class="launcher-tile"`) || !strings.Contains(body, "Shopping List") {
				t.Fatal("guest Home is missing the curated free shopping app")
			}
			for _, excluded := range []string{"Preview the Feed", "Plan my morning.", "/apps/hub-paid-fixture", "/apps/hub-private-fixture"} {
				if strings.Contains(body, excluded) {
					t.Fatalf("unexpected guest Home content: %s", excluded)
				}
			}
		}
		if (tc.path == "/" || tc.path == "/?view=kids") && strings.Contains(w.Body.String(), "hub-community-fixture") {
			t.Fatal("public community apps must not be featured automatically")
		}
		if tc.path == "/?view=kids" {
			body := w.Body.String()
			if !strings.Contains(body, `id="guest-kids-title"`) || !strings.Contains(body, "Read a story") {
				t.Fatal("Kids must introduce the free activities")
			}
			if !strings.Contains(body, `href="/apps/hub-kids-fixture"`) || strings.Contains(body, "hub-free-fixture") ||
				strings.Contains(body, "hub-paid-fixture") || strings.Contains(body, "hub-private-fixture") ||
				strings.Contains(body, "data-demo-form") || strings.Contains(body, "guest-news-title") {
				t.Fatal("Kids must show free public Kids apps without the guest assistant or news")
			}
		}
		if tc.accept == "application/json" && !strings.Contains(w.Header().Get("Content-Type"), "application/json") {
			t.Fatal("pricing endpoint did not return JSON")
		}
	}
}

func TestHostedWorkspaceBehindReverseProxy(t *testing.T) {
	t.Setenv("MU_DOMAIN", "micro.mu")
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/", nil)
	w := httptest.NewRecorder()
	IndexHandler(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "public-app-hub") {
		t.Fatal("configured hosted origin must show the public hub behind a reverse proxy")
	}
}

func TestGuestFeedContent(t *testing.T) {
	now := time.Now()
	posts := []*news.Post{
		nil,
		{Title: "Unsafe link", URL: "javascript:alert(1)", Category: "Invalid", PostedAt: now.Add(-time.Minute)},
		{Title: "Crypto lead", URL: "https://www.coindesk.com/lead", Category: "Crypto", PostedAt: now.Add(-time.Hour)},
		{Title: "Crypto second", URL: "https://coindesk.com/second", Category: "Crypto", PostedAt: now.Add(-2 * time.Hour)},
		{Title: "Crypto third", URL: "https://coindesk.com/third", Category: "Crypto", PostedAt: now.Add(-3 * time.Hour)},
		{Title: "Crypto fourth", URL: "https://coindesk.com/fourth", Category: "Crypto", PostedAt: now.Add(-4 * time.Hour)},
		{Title: "<b>Headline</b>", ID: "a&b", URL: "https://example.com/story", Category: "World", PostedAt: now.Add(-30 * time.Minute)},
		{Title: "Tech lead", URL: "https://tech.example/story", Category: "Tech", PostedAt: now.Add(-3 * time.Hour)},
		{Title: "UK lead", URL: "https://uk.example/story", Category: "UK", PostedAt: now.Add(-2 * time.Hour)},
		{Title: "Old headline", URL: "https://old.example/news", Category: "Politics", PostedAt: now.Add(-48 * time.Hour)},
		{Title: "Undated headline", URL: "https://unknown.example/news", Category: "Finance"},
		{Title: "Future headline", URL: "https://future.example/news", Category: "Dev", PostedAt: now.Add(time.Hour)},
	}
	body := guestNewsHTML(posts)
	if strings.Count(body, `class="collection-item"`) != 4 || !strings.Contains(body, `href="/news?id=a%26b"`) || !strings.Contains(body, "&lt;b&gt;Headline&lt;/b&gt;") || !strings.Contains(body, "example.com") {
		t.Fatalf("invalid public news preview: %s", body)
	}
	for _, excluded := range []string{"Unsafe link", "Crypto second", "Crypto third", "Crypto fourth", "Old headline", "Undated headline", "Future headline"} {
		if strings.Contains(body, excluded) {
			t.Fatalf("unbalanced or stale news preview: %s", body)
		}
	}
	for _, included := range []string{"Crypto lead", "Tech lead", "UK lead"} {
		if !strings.Contains(body, included) {
			t.Fatalf("missing %s: %s", included, body)
		}
	}
	body = guestVideoHTML([]*video.Result{nil, {ID: "invalid", Title: "Invalid video"}, {ID: "abcdefghijk", Title: "<b>Video</b>", Channel: "<channel>"}})
	if !strings.Contains(body, `href="/video?id=abcdefghijk"`) || !strings.Contains(body, `src="/video/thumb?id=abcdefghijk"`) || !strings.Contains(body, "&lt;b&gt;Video&lt;/b&gt;") || strings.Contains(body, "Invalid video") || strings.Contains(body, "<channel>") {
		t.Fatalf("invalid public video preview: %s", body)
	}
	if guestFeedCard("video", "Video", "/video", " ") != "" {
		t.Fatal("empty previews must be omitted")
	}
}

func TestPublicHomeSharingMetadata(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("MU_DOMAIN", "example.test")
	for _, tc := range []struct {
		host   string
		origin string
	}{
		{"https://micro.mu/", "https://micro.mu"},
		{"https://example.test/", "https://example.test"},
	} {
		req := httptest.NewRequest(http.MethodGet, tc.host, nil)
		req.Header.Set("X-Forwarded-Host", "untrusted.test")
		w := httptest.NewRecorder()
		IndexHandler(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("root %s: status %d", tc.host, w.Code)
		}
		head, _, _ := strings.Cut(w.Body.String(), "</head>")
		for _, want := range []string{
			`<meta property="og:title" content="Micro — Your personal AI workspace">`,
			`<meta property="og:url" content="` + tc.origin + `/">`,
			`<meta property="og:image" content="` + tc.origin + `/workspace-preview.png">`,
			`<meta name="twitter:card" content="summary_large_image">`,
		} {
			if !strings.Contains(head, want) {
				t.Errorf("%s: missing %s", tc.host, want)
			}
		}
		if strings.Contains(head, "untrusted.test") {
			t.Fatal("reflected an untrusted forwarded host into metadata")
		}
	}
}
