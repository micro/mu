package apps

import (
	"context"
	"mu/internal/auth"
	"mu/internal/flag"
	"mu/internal/service"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestModerationPublicationOnlyReturnsCurrentPublicSource(t *testing.T) {
	public := &App{ID: "public-id", Slug: "public-app", AuthorID: "owner", Name: "Public app", Description: "Useful", Tags: "tools", HTML: `<button onclick="doThing()">Run</button><script>function doThing(){location.href='https://example.com'}</script>`, Public: true, UpdatedAt: time.Now()}
	private := &App{ID: "private-id", Slug: "private-app", AuthorID: "owner", HTML: "private source"}
	unlisted := &App{ID: "wallet-id", Slug: "wallet-app", AuthorID: "x402:payer", HTML: "unlisted source", Unlisted: true}
	mutex.Lock()
	old := apps
	apps = map[string]*App{public.Slug: public, private.Slug: private, unlisted.Slug: unlisted}
	mutex.Unlock()
	t.Cleanup(func() { mutex.Lock(); apps = old; mutex.Unlock() })

	item, ok := ModerationPublication(public.Slug)
	if !ok || item.Owner != "owner" || item.Revision != appPublicationRevision(public) || !strings.Contains(item.Text, "doThing") || !strings.Contains(item.Text, "https://example.com") {
		t.Fatalf("public source was not resolved exactly: %#v", item)
	}
	for _, slug := range []string{private.Slug, unlisted.Slug} {
		if _, ok := ModerationPublication(slug); ok {
			t.Fatalf("%s source entered public moderation", slug)
		}
	}
}

func TestCatalogueRequiresCurrentReview(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("MODBOT_ENABLED", "on")
	owner := "catalogue-review-owner"
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true})
	t.Cleanup(func() { auth.RemoveAccountForTest(owner) })
	a := &App{ID: "catalogue-review-id", Slug: "catalogue-review-test", PublicSlug: "catalogue-review-public-link", Name: "Unique Review Name", HTML: "<p>Useful app</p>", AuthorID: owner, Public: true}
	private := &App{ID: "review-private", Slug: "review-private", AuthorID: owner, HTML: "private"}
	unlisted := &App{ID: "review-unlisted", Slug: "review-unlisted", AuthorID: owner, HTML: "unlisted", Unlisted: true}
	curated := &App{ID: "curated-review-id", Slug: "curated-review-test", Name: "Curated", HTML: "<p>Curated</p>", AuthorID: auth.OperatorID, Public: true}
	curated.Installation = &Installation{Catalog: defaultCatalogURL, Managed: true, Fingerprint: appFingerprint(curated)}
	mutex.Lock()
	old := apps
	apps = map[string]*App{a.Slug: a, private.Slug: private, unlisted.Slug: unlisted, curated.Slug: curated}
	mutex.Unlock()
	t.Cleanup(func() { mutex.Lock(); apps = old; mutex.Unlock() })
	c, ok := ModerationPublication(a.Slug)
	if !ok {
		t.Fatal("pending submission invisible to moderation")
	}
	check := func(want bool) {
		t.Helper()
		if catalogueVisible(a) != want || (len(ByAuthor(owner)) == 1) != want || (len(SearchApps("Unique Review Name")) == 1) != want || eligibleForShowcase(a) != want || (resolveLink(a.Slug) != nil) != want {
			t.Fatalf("inconsistent public projection want %t", want)
		}
		ctx := service.WithAccount(context.Background(), "visitor")
		var rsp AppSearchResponse
		if err := (Server{}).Search(ctx, &AppSearchRequest{Query: "Unique Review Name"}, &rsp); err != nil || strings.Contains(rsp.Text, "- "+a.Name+" (") != want {
			t.Fatalf("Search %+v %v", rsp, err)
		}
		var read AppReadResponse
		if err := (Server{}).Read(ctx, &AppReadRequest{Slug: a.Slug}, &read); (err == nil) != want {
			t.Fatalf("Read %v", err)
		}
		for _, path := range []string{"/apps/" + a.Slug + "?raw=1", "/apps/" + a.PublicSlug + "?raw=1", "/apps/" + a.Slug + "/icon.svg"} {
			r := httptest.NewRequest(http.MethodGet, path, nil)
			w := httptest.NewRecorder()
			Handler(w, r)
			if !want && w.Code != 404 {
				t.Fatalf("pending resource %s returned %d", path, w.Code)
			}
			if want && w.Code != 200 {
				t.Fatalf("approved resource %s returned %d", path, w.Code)
			}
		}
	}
	check(false)
	if notice := publicationNotice(a, false); !strings.Contains(notice, "Modbot") || strings.Contains(notice, "/admin/") {
		t.Fatal("authors need a review explanation without admin controls")
	}
	if notice := publicationNotice(a, true); !strings.Contains(notice, "/admin/flagged?reference="+a.Slug) {
		t.Fatal("admin must be able to find the pending revision")
	}
	if a.visibilityLabel() != "Pending review" || catalogueVisible(private) || catalogueVisible(unlisted) || !catalogueVisible(curated) {
		t.Fatal("incorrect initial visibility")
	}
	if _, _, err := (appModeration{}).ReportPublic(a.Slug, "pending-reporter"); err == nil {
		t.Fatal("pending app revision accepted a community report")
	}
	if got, err := ModerationApprove(c); !got || err != nil {
		t.Fatalf("review %t %v", got, err)
	}
	if flag.IsApprovedRevision("app", a.Slug, c.Revision) {
		t.Fatal("automatic approval prevented report reconsideration")
	}
	flag.Load() // persisted proof
	check(true)
	if count, already, err := (appModeration{}).ReportPublic(a.Slug, "visible-reporter"); err != nil || already || count != 1 {
		t.Fatalf("visible app report count=%d already=%t err=%v", count, already, err)
	}
	mutex.Lock()
	a.HTML = "<p>Revised app</p>"
	mutex.Unlock()
	check(false)
	if _, _, err := (appModeration{}).ReportPublic(a.Slug, "edited-reporter"); err == nil {
		t.Fatal("edited pending revision accepted a community report")
	}
	if got, err := ModerationApprove(c); got || err != nil {
		t.Fatalf("stale decision accepted %t %v", got, err)
	}
	next, _ := ModerationPublication(a.Slug)
	if err := flag.ApproveRevision("app", a.Slug, next.Revision); err != nil {
		t.Fatal(err)
	}
	check(true)
	if hidden, _, err := ModerationHide(next, "OPERATOR_REVIEW"); err != nil || !hidden {
		t.Fatal(err)
	}
	check(false)
	if applied, _, err := ModerationRestore(c); err != nil || applied || !flag.IsHidden("app", a.Slug) {
		t.Fatalf("stale app restore applied=%t hidden=%t err=%v", applied, flag.IsHidden("app", a.Slug), err)
	}
	if applied, transition, err := ModerationRestore(next); err != nil || !applied || transition == "" || flag.IsHidden("app", a.Slug) {
		t.Fatalf("current app restore applied=%t transition=%q hidden=%t err=%v", applied, transition, flag.IsHidden("app", a.Slug), err)
	}
	check(true)
	// Edits to a release-curated package also need review.
	curated.HTML = "<p>Locally modified</p>"
	if catalogueVisible(curated) {
		t.Fatal("curated bypass survived modification")
	}
	r := httptest.NewRequest(http.MethodGet, "/apps/"+unlisted.Slug+"?raw=1", nil)
	w := httptest.NewRecorder()
	Handler(w, r)
	if w.Code != 200 {
		t.Fatalf("explicit unlisted link unavailable %d", w.Code)
	}
}
