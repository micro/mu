package apps

import (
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
