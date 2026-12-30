package studio

import (
	"net/http"
	"net/http/httptest"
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
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `href="/pricing"`) || !strings.Contains(w.Body.String(), `href="/signup?redirect=%2Fstudio"`) || strings.Contains(w.Body.String(), "request_key") {
		t.Fatal("expected public Studio introduction without private builder")
	}
	if !strings.Contains(w.Body.String(), `id="guest-studio-title">Create apps and agents.</h1>`) || strings.Contains(w.Body.String(), "<blockquote>") {
		t.Fatal("public Studio should introduce the product before the cards")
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
	// The signed-in root is the Apps management collection, not a separate tab.
	r = httptest.NewRequest("GET", "/studio", nil)
	r.AddCookie(&http.Cookie{Name: "session", Value: sess.Token})
	w = httptest.NewRecorder()
	Handler(w, r)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `href="/studio?type=apps" aria-current="page"`) || !strings.Contains(w.Body.String(), `href="/studio?view=new-app"`) || strings.Contains(w.Body.String(), `action="/apps/generate"`) {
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
	for _, want := range []string{`action="/apps/generate"`, `name="request_key"`, `name="description"`, `href="/studio?type=agents"`, `href="/studio?type=workflows"`, `href="/studio?type=apps" aria-current="page"`} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(body, `id="builds"`) || !strings.Contains(body, `href="/studio?type=apps"`) {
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
	body := myApps([]apps.SavedApp{{Slug: "game", Name: "A <game>"}}, "csrf")
	for _, want := range []string{"A &lt;game&gt;", `action="/studio/continue"`, "/apps/game/edit", "/apps/game/versions", "/apps/game/share"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %s", want)
		}
	}
	if !strings.Contains(myApps(nil, "csrf"), `href="/studio?view=new-app"`) {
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

func TestStudioNavigationGroupsAppManagement(t *testing.T) {
	for _, active := range []string{"create", "apps", "builds", "sales"} {
		nav := tabs(active)
		if strings.Count(nav, "<nav") != 1 || strings.Contains(nav, "Requests") || !strings.Contains(tabs("templates"), `href="/studio?type=workflows" aria-current="page"`) {
			t.Error(nav)
		}
		for _, label := range []string{">Apps</a>", ">Agents</a>", ">Workflows</a>"} {
			if !strings.Contains(nav, label) {
				t.Errorf("missing primary destination %s", label)
			}
		}
		if !strings.Contains(nav, `href="/studio?type=apps" aria-current="page"`) || strings.Contains(nav, "view=builds") || strings.Contains(nav, "view=sales") {
			t.Errorf("app-management view %s should activate Apps only: %s", active, nav)
		}
		actions := appActions(active)
		if active == "apps" {
			for _, target := range []string{"new-app", "builds", "sales", "requests"} {
				if !strings.Contains(actions, "view="+target) {
					t.Error(target)
				}
			}
		} else if !strings.Contains(actions, "type=apps") || strings.Contains(actions, "view=new-app") {
			t.Errorf("unexpected secondary actions %s", actions)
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
