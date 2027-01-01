package apps

import (
	"mu/internal/auth"
	"strings"
	"testing"
)

func TestDirectStudioRelease(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("MODBOT_ENABLED", "on")
	const owner = "studio-publisher"
	for _, id := range []string{owner, "other-publisher", "maker"} {
		auth.SetAccountForTest(&auth.Account{ID: id, Approved: true, Admin: id != "maker"})
		t.Cleanup(func() { auth.RemoveAccountForTest(id) })
	}
	a := &App{ID: "studio-private", Name: "Studio test", AuthorID: owner, Slug: "studio-private", HTML: "<p>Initial</p>"}
	mutex.Lock()
	old := apps
	apps = map[string]*App{a.Slug: a}
	mutex.Unlock()
	t.Cleanup(func() { mutex.Lock(); apps = old; mutex.Unlock() })
	for _, who := range []string{"maker", "other-publisher"} {
		if PublishFromStudio(who, a.Slug, releaseToken(a)) == nil {
			t.Fatal("foreign publish")
		}
	}
	token := releaseToken(a)
	a.HTML = "<p>Changed</p>"
	if PublishFromStudio(owner, a.Slug, token) == nil || a.Public {
		t.Fatal("stale release")
	}
	if err := PublishFromStudio(owner, a.Slug, releaseToken(a)); err != nil || !catalogueVisible(a) {
		t.Fatal("direct release", err)
	}
	a.HTML = "<p>Changed again</p>"
	if catalogueVisible(a) {
		t.Fatal("new version inherited approval")
	}
	if err := PublishFromStudio(owner, a.Slug, releaseToken(a)); err != nil || !catalogueVisible(a) {
		t.Fatal("pending release", err)
	}
}

func TestReviewAIOutput(t *testing.T) {
	if !directAIText(`const reply=await mu.ai("prompt"); out.textContent=typeof reply==='string'?reply:'missing'`) {
		t.Fatal("missed raw Pulse summary")
	}
	if directAIText(`const reply=await mu.ai("prompt"); showSummary(out,reply)`) {
		t.Fatal("flagged formatted summary")
	}
}

func TestStudioProjectMetadata(t *testing.T) {
	mutex.Lock()
	original := apps
	apps = map[string]*App{"scout": {AuthorID: "owner", Name: "Scout", Slug: "scout", Description: "London engineering roles", HTML: "private source"}}
	mutex.Unlock()
	defer func() { mutex.Lock(); apps = original; mutex.Unlock() }()
	if ProjectSummary("other", "scout") != "" {
		t.Fatal("foreign project")
	}
	got := ProjectSummary("owner", "scout")
	if !strings.Contains(got, "London engineering roles") || strings.Contains(got, "private source") {
		t.Fatal(got)
	}
}

func TestPendingStudioDraftAndApproval(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("MODBOT_ENABLED", "on")
	const owner = "studio-test-decision"
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true, Admin: true})
	defer auth.RemoveAccountForTest(owner)
	a := &App{ID: "pending-test", Slug: "pending-test", AuthorID: owner, Name: "Pending", Public: true, HTML: "<p>Test</p>", ForkedFrom: "starter"}
	mutex.Lock()
	old := apps
	apps = map[string]*App{a.Slug: a}
	mutex.Unlock()
	defer func() { mutex.Lock(); apps = old; mutex.Unlock() }()
	item, _, ok := StudioReview(owner, a.Slug)
	if !ok || item.ReleaseToken == "" || item.DraftToken == "" {
		t.Fatal(item)
	}
	if err := WithdrawFromStudio(owner, a.Slug, item.DraftToken); err != nil || a.Public {
		t.Fatal("withdraw", err)
	}
	if PublishFromStudio(owner, a.Slug, item.ReleaseToken) == nil {
		t.Fatal("stale approval")
	}
	a.Public = true
	item, _, _ = StudioReview(owner, a.Slug)
	if err := PublishFromStudio(owner, a.Slug, item.ReleaseToken); err != nil || !catalogueVisible(a) {
		t.Fatal("approval", err)
	}
}

func TestProjectInterfaceFacts(t *testing.T) {
	doc := `<title>Scout</title><button>Saved</button><script>const secret="not a label";mu.service('web','Jobs',{})</script>`
	if interfaceLabels(doc) != "Scout | Saved" || strings.Join(serviceRefs(doc), ",") != "web.jobs" {
		t.Fatal(interfaceLabels(doc), serviceRefs(doc))
	}
}
