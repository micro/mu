package studio

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"mu/internal/auth"
	"mu/service/apps"
)

func TestStudioUsesPrivateAppBuilder(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "studio-owner"
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true})
	defer auth.RemoveAccountForTest(owner)
	r := httptest.NewRequest("GET", "/studio", nil)
	w := httptest.NewRecorder()
	Handler(w, r)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/?view=studio" {
		t.Fatal("expected public Studio tab")
	}
	preview := PublicPreview(r)
	if !strings.Contains(preview, `href="/pricing"`) || !strings.Contains(preview, `href="/signup?redirect=%2Fstudio"`) || strings.Contains(preview, "request_key") {
		t.Fatal("expected preview without private builder")
	}
	for _, path := range []string{"/studio?view=apps", "/studio?view=builds", "/studio?view=agents", "/studio?view=workflows", "/studio?retry=private"} {
		r = httptest.NewRequest("GET", path, nil)
		w = httptest.NewRecorder()
		Handler(w, r)
		if w.Code == http.StatusOK || !strings.Contains(w.Header().Get("Location"), "/login") {
			t.Fatal("private Studio views must require sign-in")
		}
	}
	sess, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	// The signed-in root is the Projects collection, not a separate tab.
	r = httptest.NewRequest("GET", "/studio", nil)
	r.AddCookie(&http.Cookie{Name: "session", Value: sess.Token})
	w = httptest.NewRecorder()
	Handler(w, r)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `href="/studio" aria-current="page"`) || !strings.Contains(w.Body.String(), `href="/studio?view=new-app"`) || strings.Contains(w.Body.String(), `action="/apps/generate"`) {
		t.Fatal("Studio root must show app management with explicit authoring action")
	}
	r = httptest.NewRequest("GET", "/studio?view=new-app", nil)
	r.AddCookie(&http.Cookie{Name: "session", Value: sess.Token})
	w = httptest.NewRecorder()
	Handler(w, r)
	body := w.Body.String()
	if w.Code != http.StatusOK || strings.Contains(body, `href="/apps/new"`) {
		t.Fatal("expected a regular user's Studio page")
	}
	for _, want := range []string{`action="/apps/generate"`, `name="request_key"`, `name="description"`, `href="/studio?view=review"`, `href="/studio" aria-current="page"`} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(body, `id="builds"`) || !strings.Contains(body, `href="/studio"`) {
		t.Fatal("Create should link to projects without rendering it")
	}
	r = httptest.NewRequest("GET", "/studio?view=builds", nil)
	r.AddCookie(&http.Cookie{Name: "session", Value: sess.Token})
	w = httptest.NewRecorder()
	Handler(w, r)
	body = w.Body.String()
	if w.Code != http.StatusOK || !strings.Contains(body, `id="builds"`) || strings.Contains(body, `action="/apps/generate"`) || strings.Contains(body, `href="/agent/new"`) {
		t.Fatal("Builds should show history without creation forms")
	}
}

func TestBuildHistory(t *testing.T) {
	body := buildHistory([]apps.BuildStatusResponse{
		{ID: "london", State: "failed", Prompt: "Explore <London>"},
		{ID: "next", State: "generating", Prompt: "New game"},
		{ID: "done", State: "complete", Prompt: "Puzzle"},
	})
	if strings.Count(body, `class="list-row"`) != 3 {
		t.Fatal("expected one row per build")
	}
	for _, want := range []string{"Explore &lt;London&gt;", "/apps/builds/london", "Failed", "Building", "Ready", "Open app"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
}

func TestMyApps(t *testing.T) {
	body := releaseProjects([]apps.SavedApp{{Slug: "game", Name: "A <game>"}})
	for _, want := range []string{"A &lt;game&gt;", `href="/studio?view=review&amp;slug=game"`} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %s", want)
		}
	}
	if !strings.Contains(releaseProjects(nil), `href="/studio?view=new-app"`) {
		t.Fatal("empty list should offer creation")
	}
}

func TestShowcaseCard(t *testing.T) {
	body := showcaseCard("xyz-showcase", []apps.StudioTile{{Name: "<Game>", Slug: "game", IconSlug: "build-one"}})
	for _, want := range []string{"See what others have built", `href="/apps/xyz-showcase"`, `href="/apps/game"`, `src="/apps/build-one/icon.svg"`, "&lt;Game&gt;"} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing %s in %s", want, body)
		}
	}
}

func TestStudioNavigation(t *testing.T) {
	for _, active := range []string{"review", "apps", "workflows", "agents", "create", "catalogue"} {
		nav := tabs(active)
		if strings.Count(nav, "href=") != 3 || !strings.Contains(nav, ">Review</a>") || !strings.Contains(nav, ">Projects</a>") || strings.Contains(nav, "Agents") || strings.Contains(nav, "Workflows") {
			t.Fatal(nav)
		}
	}
}
func TestPilotAdminReview(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	started := time.Now().UTC()
	c := apps.Commission{Title: "Review", Started: started, Owner: "pilot-admin", Week: "2026-W01"}
	if err := apps.ProposeCommission(c); err != nil {
		t.Fatal(err)
	}
	if err := apps.UpdateProposal(c.Owner, c.Week, "approve"); err != nil {
		t.Fatal(err)
	}
	if ok, err := apps.ClaimCommission(c); err != nil || !ok {
		t.Fatal(err)
	}
	const source = "<script>privateDraft()</script>"
	if err := apps.FinishCommission(started, source, "OK"); err != nil {
		t.Fatal(err)
	}
	for _, user := range []*auth.Account{{ID: "pilot-member", Approved: true}, {ID: "pilot-admin", Approved: true, Admin: true}} {
		auth.SetAccountForTest(user)
		defer auth.RemoveAccountForTest(user.ID)
		session, err := auth.CreateSession(user.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, download := range []bool{false, true} {
			path := "/studio?view=builds"
			if download {
				path += "&pilot-source=1"
			}
			r := httptest.NewRequest("GET", path, nil)
			r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
			w := httptest.NewRecorder()
			Handler(w, r)
			if !download {
				if strings.Contains(w.Body.String(), source) || strings.Contains(w.Body.String(), "Ready for review") != user.Admin {
					t.Fatal("review visibility")
				}
			} else if user.Admin {
				if w.Body.String() != source || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/plain") || !strings.HasPrefix(w.Header().Get("Content-Disposition"), "attachment") {
					t.Fatal("download must be inert")
				}
			} else if w.Code != 404 || strings.Contains(w.Body.String(), source) {
				t.Fatal("leaked draft")
			}
		}
	}
}

func TestProposalApproval(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("STUDIO_AGENT", "pilot")
	t.Setenv("STUDIO_OWNER", "operator")
	if err := apps.ProposeCommission(apps.Commission{Owner: "operator", Week: "W1", Title: "Proposal", Started: time.Now()}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		id     string
		csrf   bool
		status int
	}{
		{"other", true, 403}, {"operator", false, 403}, {"operator", true, 303}, {"operator", true, 409},
	} {
		auth.SetAccountForTest(&auth.Account{ID: tc.id, Admin: true, Approved: true})
		defer auth.RemoveAccountForTest(tc.id)
		session, err := auth.CreateSession(tc.id)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("POST", "/studio?view=proposal", strings.NewReader("week=W1&decision=approve"))
		r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if tc.csrf {
			r.Header.Set("X-CSRF-Token", auth.CSRFToken(r))
		}
		w := httptest.NewRecorder()
		Handler(w, r)
		if w.Code != tc.status {
			t.Fatalf("%+v got %d", tc, w.Code)
		}
	}
}

func TestProjectLinks(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "project-link-test"
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true, Admin: true})
	defer auth.RemoveAccountForTest(owner)
	sess, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	create := func(slug string) *apps.App {
		a, err := apps.CreateApp(owner, slug, slug, "A project description", "", "<p>Test</p>", "", 0, false)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { apps.DeleteApp(a.Slug) })
		return a
	}
	root := create("studio-root-test")
	child := create("studio-child-test")
	post := func(key string) int {
		req := httptest.NewRequest("POST", "/studio?view=components", strings.NewReader(url.Values{"slug": {root.Slug}, "part": {key}}.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.AddCookie(&http.Cookie{Name: "session", Value: sess.Token})
		req.Header.Set("X-CSRF-Token", auth.CSRFToken(req))
		w := httptest.NewRecorder()
		Handler(w, req)
		return w.Code
	}
	if code := post("app/" + child.ID); code != 303 {
		t.Fatal(code)
	}
	if code := post("agent/foreign"); code != 400 {
		t.Fatal(code)
	}
	_, own, e := membership(owner, root.ID)
	if e != nil || !own["app/"+child.ID] {
		t.Fatal(e, own)
	}
	_, other, e := membership("other", root.ID)
	if e != nil || len(other) > 0 {
		t.Fatal("leaked membership")
	}
	for _, path := range []string{"/studio?view=review&slug=" + root.Slug, "/studio?view=review", "/studio?view=catalogue", "/studio?view=new-app&starter=scout"} {
		req := httptest.NewRequest("GET", path, nil)
		req.AddCookie(&http.Cookie{Name: "session", Value: sess.Token})
		w := httptest.NewRecorder()
		Handler(w, req)
		if w.Code != 200 {
			t.Fatal(path, w.Code)
		}
		body := w.Body.String()
		if strings.Contains(path, "slug=") && (!strings.Contains(body, "data-studio-project=") || !strings.Contains(body, "<h2>Activity</h2>") || !strings.Contains(body, "App · "+child.Name)) {
			t.Fatal("project details missing")
		}
		if strings.Contains(path, "starter=") && !strings.Contains(body, "London engineering roles") {
			t.Fatal("starter not loaded")
		}
	}
}
