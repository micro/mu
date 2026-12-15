package apps

import (
	"context"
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
	call("ann", "submit", "second", false, false)
	call("ben", "submit", "other", false, true)
	call("", "vote", "planner", false, false)
	call("ann", "vote", "planner", false, false)
	call("ben", "vote", "planner", false, true)
	call("ben", "vote", "planner", false, true)
	call("ann", "submit", "planner", false, true)
	call("", "", "", false, true)
	if len(page.Items) != 2 || page.Items[0].Slug != "planner" || page.Items[0].Votes != 1 {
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
	if len(page.Items) != 1 || page.Items[0].Slug != "other" {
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
