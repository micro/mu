package server

import (
	"mu/internal/app"
	"mu/internal/site"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"mu/internal/auth"

	"mu/internal/thread"
	"mu/service/apps"
)

func TestLandingHomeAndLegacyConversationRoutes(t *testing.T) {
	t.Setenv("MU_PUBLIC_HOME", "full")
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
		{"/?view=apps", true, 303, "/home?view=apps"}, {"/?view=apps&pricing=paid", true, 303, "/home?view=apps&pricing=paid"},
		{"/?view=studio", true, 303, "/studio"}, {"/?view=studio", false, 200, ""},
		{"/?view=kids", true, 303, "/home?view=kids"}, {"/?view=kids", false, 200, ""},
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
		signup := "/signup"
		if tc.path == "/?view=feed" {
			signup += "?redirect=%2Fhome%3Fview%3Dfeed"
		} else if tc.path == "/?view=studio" {
			signup += "?redirect=%2Fstudio"
			if !tc.signed && (!strings.Contains(w.Body.String(), `id="guest-studio-title"`) || strings.Contains(w.Body.String(), `class="guest-welcome"`)) {
				t.Fatal("expected inline Studio preview")
			}
		} else if tc.path == "/?view=kids" {
			signup += "?redirect=%2Fhome%3Fview%3Dkids"
		}
		if !tc.signed && (!strings.Contains(w.Body.String(), `href="`+signup+`">Signup</a>`) || !strings.Contains(w.Body.String(), `href="/about"`)) {
			t.Fatal("landing lacks signup or About navigation")
		}
	}
}

func TestPublicStartPageMatchesAcrossInstallations(t *testing.T) {
	t.Setenv("MU_PUBLIC_HOME", "full")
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

func TestPublicLandingAppJourney(t *testing.T) {
	t.Setenv("MU_PUBLIC_HOME", "full")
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
	t.Setenv("MU_PUBLIC_HOME", "full")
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
		{"/pricing", "text/html", "", site.PricingHandler, 200},
		{"/pricing", "application/json", "", site.PricingHandler, 200},
		{"/about", "text/html", "", site.AboutHandler, 200},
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
			if !strings.Contains(body, `href="/login"`) || !strings.Contains(body, `href="/apps">Apps</a>`) || !strings.Contains(body, `href="/about"`) || strings.Contains(body, "heymicro.org") ||
				!strings.Contains(body, `href="/privacy"`) || !strings.Contains(body, `href="/status"`) || strings.Contains(body, `landing-introduction`) {
				t.Fatal("public app hub is missing app or sign-in navigation")
			}
			for _, control := range []string{`data-demo-form`, `id="guest-home-title">Micro`, `id="guest-apps"`, `href="/?view=feed"`, `id="guest-live"`, `href="/about">About</a>`, `href="/privacy">Privacy</a>`, `href="/status">Status</a>`, `href="/signup">Signup</a>`} {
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
			if !strings.Contains(body, `id="guest-kids-title"`) || !strings.Contains(body, "guest-kids-grid") {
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

func TestPublicHomeSharingMetadata(t *testing.T) {
	t.Setenv("MU_PUBLIC_HOME", "full")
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

func TestPublicPageIntroductions(t *testing.T) {
	t.Setenv("MU_PUBLIC_HOME", "full")
	for path, handler := range map[string]http.HandlerFunc{
		"/about": site.AboutHandler, "/developers": site.DevelopersHandler, "/pricing": site.PricingHandler, "/privacy": site.PrivacyHandler, "/status": app.StatusHandler,
		"/": IndexHandler, "/?view=feed": IndexHandler, "/?view=apps": IndexHandler, "/?view=studio": IndexHandler, "/?view=kids": IndexHandler,
	} {
		t.Run(path, func(t *testing.T) {
			w := httptest.NewRecorder()
			handler(w, httptest.NewRequest("GET", "https://micro.mu"+path, nil))
			body := w.Body.String()
			intro := strings.Index(body, `<div class="public-intro"><h1`)
			if w.Code != 200 || intro < 0 || strings.Count(body, "<h1") != 1 || !strings.Contains(body[intro:], "</h1><p>") {
				t.Fatal("expected one heading and introduction", w.Code)
			}
			if path == "/" || strings.HasPrefix(path, "/?") {
				if nav := strings.Index(body, `aria-label="Public Home"`); nav < 0 || nav >= intro {
					t.Fatal("expected tabs before introduction")
				}
			}
			_, footer, ok := strings.Cut(body, "<footer")
			if !ok || strings.Contains(footer, `href="/studio"`) {
				t.Fatal("unexpected footer")
			}
		})
	}
}

func TestPersonalHome(t *testing.T) {
	t.Setenv("MU_DOMAIN", "personal.example")
	t.Setenv("MU_PUBLIC_HOME", "")
	t.Setenv("MU_PUBLIC_DEMO", "true")
	for _, path := range []string{"/", "/?view=apps", "/?view=live", "/?view=feed"} {
		r := httptest.NewRequest("GET", "https://micro.mu"+path, nil)
		r.Header.Set("X-Forwarded-Host", "micro.mu")
		w := httptest.NewRecorder()
		IndexHandler(w, r)
		if w.Code != 303 || !strings.HasPrefix(w.Header().Get("Location"), "/login") || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
			t.Fatalf("%s: %d %v", path, w.Code, w.Header())
		}
	}
	w := httptest.NewRecorder()
	IndexHandler(w, httptest.NewRequest("POST", "/", nil))
	if w.Code != 403 {
		t.Fatal("personal root accepted anonymous prompt")
	}
	const owner = "personal-home-owner"
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true})
	defer auth.RemoveAccountForTest(owner)
	session, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/", nil)
	r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
	w = httptest.NewRecorder()
	IndexHandler(w, r)
	if w.Header().Get("Location") != "/home" {
		t.Fatalf("signed-in: %v", w.Header())
	}
}
func TestCompactPublicHome(t *testing.T) {
	t.Setenv("MU_DOMAIN", "example.test")
	t.Setenv("MU_PUBLIC_HOME", "true")
	t.Setenv("MU_PUBLIC_DEMO", "true")
	w := httptest.NewRecorder()
	IndexHandler(w, httptest.NewRequest("GET", "/", nil))
	body := w.Body.String()
	if w.Code != 200 || !strings.Contains(body, "data-demo-form") || !strings.Contains(body, `href="/signup"`) {
		t.Fatal("missing public controls")
	}
	for _, id := range []string{"guest-services", "guest-apps", "guest-live", "guest-recent", "guest-showcase"} {
		if strings.Contains(body, `id="`+id+`"`) {
			t.Errorf("unexpected %s", id)
		}
	}
}
