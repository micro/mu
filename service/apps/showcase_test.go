package apps

import (
	"context"
	"mu/internal/auth"
	"mu/internal/data"
	"mu/internal/service"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestShowcase(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if showcaseWeek(time.Date(2026, 12, 13, 23, 59, 0, 0, time.UTC)) == showcaseWeek(time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)) {
		t.Fatal("week must change at Monday UTC")
	}
	mutex.Lock()
	old := apps
	apps = map[string]*App{
		"build-one": {ID: "one", Slug: "build-one", PublicSlug: "planner", Public: true, AuthorID: "ann", Name: "Planner"},
		"second":    {ID: "two", Slug: "second", Public: true, AuthorID: "ann"},
		"other":     {ID: "three", Slug: "other", Public: true, AuthorID: "ben"},
		"hidden":    {ID: "four", Slug: "hidden", AuthorID: "ann"},
		"paid":      {ID: "five", Slug: "paid", AuthorID: "ann", Price: 2, Public: true},
	}
	mutex.Unlock()
	defer func() { mutex.Lock(); apps = old; mutex.Unlock() }()
	var page ShowcaseResponse
	call := func(user, action, slug string, remove, ok bool) {
		t.Helper()
		err := runShowcase(service.WithAccount(context.Background(), user), action, slug, remove, &page)
		if (err == nil) != ok {
			t.Fatalf("%s %s %s: %v", user, action, slug, err)
		}
	}
	call("", "", "", false, true)
	call("ann", "submit", "hidden", false, false)
	call("ann", "submit", "paid", false, false)
	call("ben", "submit", "planner", false, false)
	call("ann", "submit", "planner", false, true)
	call("ann", "submit", "second", false, true)
	call("ben", "submit", "other", false, true)
	call("", "vote", "planner", false, false)
	call("ann", "vote", "planner", false, false)
	call("ben", "vote", "planner", false, true)
	call("ben", "vote", "planner", false, true)
	call("ann", "submit", "planner", false, false)
	call("", "", "", false, true)
	if len(page.Items) != 3 || page.Items[0].Slug != "planner" || page.Items[0].Votes != 1 {
		t.Fatal(page)
	}
	call("ben", "vote", "planner", true, true)
	if page.Items[0].Votes != 0 {
		t.Fatal(page)
	}
	mutex.Lock()
	apps["build-one"].Public = false
	mutex.Unlock()
	call("", "", "", false, true)
	if len(page.Items) != 2 || page.Items[0].Slug == "planner" || page.Items[1].Slug == "planner" {
		t.Fatal(page)
	}
}

func TestShowcaseSDK(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := service.Register(Spec); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		code int
	}{{"Showcase", 200}, {"Submit", 401}, {"Upvote", 401}, {"Edit", 404}, {"Read", 404}, {"Share", 404}, {"Collection", 404}} {
		r := httptest.NewRequest("POST", "/apps/showcase/sdk/service", strings.NewReader(`{"service":"apps","method":"`+tc.name+`","args":{}}`))
		w := httptest.NewRecorder()
		handleSDKService(w, r, "showcase")
		if w.Code != tc.code {
			t.Errorf("%s got %d: %s", tc.name, w.Code, w.Body.String())
		}
	}
	if !publicServiceRead("apps", "Showcase") || publicServiceRead("apps", "Upvote") {
		t.Fatal("bad public methods")
	}
}

func TestLaunchShowcase(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	ctx := context.Background()
	old := apps
	apps = map[string]*App{}
	defer func() { apps = old }()
	t.Setenv(xyzSyncSetting, "on")
	launchApps := []string{"kanban", "test-app", "another", "fourth", "fifth"}
	for _, slug := range launchApps {
		addXYZApp(catalogEntry{Slug: slug, Placements: []string{"featured"}}, CreateRequest{Name: slug})
	}
	apps["local"] = &App{ID: "local", Slug: "local", Public: true, AuthorID: "ann", PublicSlug: "planner"}
	seed := func() {
		t.Helper()
		if err := runShowcase(ctx, "seed", "", false, nil); err != nil {
			t.Fatal(err)
		}
	}
	var page ShowcaseResponse
	if err := runShowcase(service.WithAccount(ctx, "ann"), "submit", "planner", false, &page); err != nil {
		t.Fatal(err)
	}
	seed()
	if err := runShowcase(ctx, "", "", false, &page); err != nil || len(page.Items) != len(launchApps)+1 {
		t.Fatal(err, page)
	}
	for _, entry := range page.Items {
		if entry.Votes != 0 || (entry.Slug != "planner" && entry.Author != "Micro") {
			t.Fatal(entry)
		}
	}
	if err := runShowcase(service.WithAccount(ctx, auth.OperatorID), "submit", "kanban", false, &page); err == nil {
		t.Fatal("manual catalogue submission allowed")
	}
	if err := runShowcase(service.WithAccount(ctx, "ann"), "vote", "kanban", false, &page); err != nil {
		t.Fatal(err)
	}
	seed()
	if err := runShowcase(ctx, "", "", false, &page); err != nil || page.Items[0].Slug != "kanban" || page.Items[0].Votes != 1 {
		t.Fatal(err, page)
	}
	_, tiles := StudioPreview(ctx)
	if len(tiles) != 5 || tiles[0].Slug != "kanban" {
		t.Fatal(tiles)
	}
	if err := data.SaveJSON("apps-showcase.json", showcaseBoard{Week: "2000-W01", Seeded: true}); err != nil {
		t.Fatal(err)
	}
	seed()
	if err := runShowcase(ctx, "", "", false, &page); err != nil || len(page.Items) != 0 {
		t.Fatal(err, page)
	}
	_, tiles = StudioPreview(ctx)
	if len(tiles) != 5 {
		t.Fatal(tiles)
	}
}

func TestShowcaseExternal(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const link = "https://leonardaustin.com/labs/lighthouse/"
	var page ShowcaseResponse
	check := func(user, action, slug string, remove, want bool) {
		t.Helper()
		e := runShowcase(service.WithAccount(context.Background(), user), action, slug, remove, &page)
		if (e == nil) != want {
			t.Fatalf("%s: %v", slug, e)
		}
	}
	for _, s := range []string{"http://example.com", "https://localhost/", "https://127.0.0.1", "https://micro.mu/apps/demo", "https://me@example.com", "javascript:alert(1)"} {
		check("ann", "submit", s, false, false)
	}
	check("ann", "submit", link, false, true)
	check("ann", "submit", "https://www.gamewish.co/games/wishlight", false, true)
	check("ann", "submit", "https://WWW.gamewish.co/games/wishlight/?utm_source=test#top", false, false)
	check("ann", "submit", "https://other.example/", false, true)
	check("ann", "submit", "https://fourth.example/", false, false)
	check("ben", "submit", link, false, false)
	check("ann", "vote", link, false, false)
	check("ben", "vote", link, false, true)
	check("ben", "vote", link, false, true)
	if len(page.Items) != 3 || page.Items[0].Slug != link || page.Items[0].Name != "Lighthouse" || page.Items[0].Votes != 1 {
		t.Fatal(page)
	}
	check("ben", "vote", link, true, true)
	if page.Items[0].Votes != 0 {
		t.Fatal(page)
	}
}

func TestShowcaseDailyLimit(t *testing.T) {
	now := time.Date(2026, 12, 15, 23, 59, 59, 0, time.UTC)
	b := showcaseBoard{Entries: map[string]*showcaseRecord{"owner": {AppID: "legacy", Submitted: now.Unix(), Voters: map[string]bool{"vote": true}}}}
	for _, key := range []string{"app/second", "link/third"} {
		if err := b.add("owner", key, &showcaseRecord{}, now); err != nil {
			t.Fatal(err)
		}
	}
	if err := b.add("owner", "app/fourth", &showcaseRecord{}, now); err == nil || !strings.Contains(err.Error(), "midnight UTC") {
		t.Fatal(err)
	}
	if err := b.add("other", "app/fourth", &showcaseRecord{}, now); err != nil {
		t.Fatal(err)
	}
	if err := b.add("owner", "app/fifth", &showcaseRecord{}, now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if !b.Entries["owner"].Voters["vote"] || len(b.Entries) != 5 {
		t.Fatal(b)
	}
}
