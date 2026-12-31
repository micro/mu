package apps

import (
	"mu/internal/auth"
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
