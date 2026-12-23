package apps

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"mu/internal/auth"
	"mu/internal/service"
)

func TestGeneratedAppLifecycle(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "lifecycle-owner"
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true})
	defer auth.RemoveAccountForTest(owner)
	sess, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	a := &App{ID: "lifecycle", Slug: "build-lifecycle", Name: "Orbit Puzzle", AuthorID: owner, HTML: "<p>Original</p>"}
	mutex.Lock()
	snapshotVersion(a, "Initial version")
	apps[a.Slug] = a
	mutex.Unlock()
	defer func() { mutex.Lock(); delete(apps, a.Slug); mutex.Unlock() }()
	ctx := service.WithAccount(context.Background(), owner)
	foreign := service.WithAccount(context.Background(), "other")
	server := Server{}
	req := &AppReadRequest{Slug: a.Slug}
	get := func(path string, signed bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		if signed {
			r.AddCookie(&http.Cookie{Name: "session", Value: sess.Token})
		}
		w := httptest.NewRecorder()
		Handler(w, r)
		return w
	}
	// The browser polls the build status before reloading the same URL.
	job := &BuildJob{ID: "lifecycle", Account: owner, State: "complete", App: a}
	buildMu.Lock()
	buildJobs[job.ID] = job
	buildMu.Unlock()
	defer func() { buildMu.Lock(); delete(buildJobs, job.ID); buildMu.Unlock() }()
	if status := buildStatus(job); status.URL != "/apps/"+a.Slug {
		t.Fatal("private build status", status.URL)
	}
	if preview := get("/apps/builds/"+job.ID, true); preview.Code != http.StatusSeeOther || preview.Header().Get("Location") != "/apps/"+a.Slug {
		t.Fatal("build did not open private preview", preview.Code, preview.Header())
	}
	if _, err := readBuild(job.ID, "other"); err == nil {
		t.Fatal("another account could read the build")
	}
	const link = "/apps/orbit-puzzle"
	if get(link, false).Code != 404 || !strings.Contains(get("/apps/"+a.Slug, true).Body.String(), `href="/apps/build-lifecycle/share"`) {
		t.Fatal("private preview or owner Share")
	}
	var shared ShareResponse
	if err := server.Share(ctx, &ShareRequest{Slug: a.Slug, Visibility: "public"}, &shared); err != nil || shared.URL != link {
		t.Fatal(shared, err)
	}
	page := get(link, false)
	if page.Code != 200 || !strings.Contains(page.Body.String(), `id="device-share"`) || !strings.Contains(page.Body.String(), `rel="canonical" href="/apps/orbit-puzzle"`) {
		t.Fatal("missing public sharing")
	}
	if get("/apps/"+a.Slug, false).Header().Get("Location") != link || get("/apps/"+a.Slug+"?raw=1", false).Code != 200 {
		t.Fatal("preview redirect or frame broken")
	}
	if !strings.Contains(get("/apps/"+a.Slug+"/share", true).Body.String(), `data-app-share-link href="/apps/orbit-puzzle"`) {
		t.Fatal("copied link is not public URL")
	}
	mutex.Lock()
	duplicate := &App{ID: "second", Slug: "build-second", Name: a.Name, Public: true}
	assignPublicSlug(duplicate)
	mutex.Unlock()
	if duplicate.PublicSlug != "orbit-puzzle-2" {
		t.Fatal("public slug collision")
	}
	report := func(body string, csrf bool) int {
		r := httptest.NewRequest("POST", "/apps/"+a.Slug+"/diagnostics", strings.NewReader(body))
		r.AddCookie(&http.Cookie{Name: "session", Value: sess.Token})
		if csrf {
			r.Header.Set("X-CSRF-Token", auth.CSRFToken(r))
		}
		w := httptest.NewRecorder()
		Handler(w, r)
		return w.Code
	}
	const message = `{"version":1,"kind":"TypeError","line":42}`
	if report(message, false) == 204 || report(`{"kind":"TypeError","message":"private"}`, true) != 400 || report(message, true) != 204 {
		t.Fatal("diagnostic gate")
	}
	var d DiagnosticsResponse
	if server.Diagnostics(foreign, req, &d) == nil || server.Diagnostics(ctx, req, &d) != nil || len(d.Errors) != 1 || d.Errors[0].Line != 42 {
		t.Fatal("owner diagnostics")
	}
	if err := server.Edit(ctx, &EditRequest{Slug: a.Slug, Name: "New name", HTML: "<p>New</p>"}, &EditResponse{}); err != nil {
		t.Fatal(err)
	}
	if shareSlug(a.Slug) != "orbit-puzzle" || report(message, true) == 204 || server.Diagnostics(ctx, req, &d) != nil || len(d.Errors) != 0 {
		t.Fatal("stale diagnostics or URL changed")
	}
	var history VersionsResponse
	if server.Versions(foreign, req, &history) == nil || server.Versions(ctx, req, &history) != nil || len(history.Versions) != 2 {
		t.Fatal(history)
	}
	restore := &RestoreRequest{Slug: a.Slug, Version: 1, Current: 2}
	var out RestoreResponse
	if server.Restore(foreign, restore, &out) == nil || server.Restore(ctx, restore, &out) != nil || out.Version != 3 || server.Restore(ctx, restore, &out) == nil {
		t.Fatal("restore or stale guard")
	}
	if got := GetApp(a.Slug); got.HTML != "<p>Original</p>" || !got.Public || got.Name != "Orbit Puzzle" {
		t.Fatal("incorrect restoration")
	}
	if err := setVisibility(owner, a.Slug, "private"); err != nil || get(link, false).Code != 404 || get("/apps/"+a.Slug, false).Code != 404 {
		t.Fatal("share revocation")
	}
}
