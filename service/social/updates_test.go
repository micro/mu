package social

import (
	"context"
	"strings"
	"testing"
	"time"

	"mu/internal/auth"
	"mu/internal/flag"
	"mu/internal/service"
)

func TestUpdatesPreviewIsCompactAndNative(t *testing.T) {
	now := time.Now()
	posts := []*Message{
		nil,
		{ID: "external", AuthorID: "_system", Content: "External import", PostedAt: now},
		{ID: "reply", AuthorID: "user", ReplyTo: "parent", Content: "Reply content", PostedAt: now},
		{ID: "first", AuthorID: "user", Author: "<author>", Content: "<native update>", PostedAt: now},
		{ID: "second", AuthorID: "micro", Author: "Micro", Content: "Another update", PostedAt: now},
		{ID: "third", AuthorID: "user", Content: "Third update", PostedAt: now},
	}
	body := updatesPreview(posts)
	if strings.Count(body, "preview-entry") != 2 || !strings.Contains(body, "&lt;native update&gt;") || !strings.Contains(body, "&lt;author&gt;") || !strings.Contains(body, "/social/thread?id=second") || strings.Contains(body, "Third update") || strings.Contains(body, "External import") || strings.Contains(body, "Reply content") {
		t.Fatalf("unexpected native preview: %s", body)
	}
}
func TestPostRequiresCallerAndRespectsLength(t *testing.T) {
	if err := (Server{}).Post(context.Background(), &PostRequest{Content: "Public update"}, new(PostResponse)); err == nil {
		t.Fatal("anonymous agent posted")
	}
	t.Setenv("HOME", t.TempDir())
	const id = "social-test-author"
	auth.SetAccountForTest(&auth.Account{ID: id, Name: "Test author", Approved: true})
	defer auth.RemoveAccountForTest(id)
	ctx := service.WithAccount(context.Background(), id)
	for _, content := range []string{" ", strings.Repeat("界", 501)} {
		if err := (Server{}).Post(ctx, &PostRequest{Content: content}, new(PostResponse)); err == nil {
			t.Fatal("invalid update accepted")
		}
	}
	// A real service call uses the native store and attributes to the caller.
	rsp := new(PostResponse)
	if err := (Server{}).Post(ctx, &PostRequest{Content: "A useful public update."}, rsp); err != nil {
		t.Fatal(err)
	}
	if rsp.ID == "" || rsp.URL != "/social/thread?id="+rsp.ID || !strings.Contains(UpdatesPreview(), "A useful public update.") || !strings.Contains(UpdatesPreview(), `href="/@social-test-author">Test author</a>`) || !strings.Contains(AuthorPreview(id), "A useful public update.") || AuthorPreview("other-author") != "" {
		t.Fatal("native post missing from preview")
	}
	item, ok := ModerationPublication(rsp.ID)
	if !ok || item.Owner != id || item.Text != "A useful public update." || item.Revision == "" {
		t.Fatalf("native public update missing from moderation lookup: %#v", item)
	}
	if hidden, _, err := ModerationHide(item, "OPERATOR_REVIEW"); err != nil || !hidden {
		t.Fatalf("hide public update: hidden=%t err=%v", hidden, err)
	}
	stale := item
	stale.Revision = "stale"
	if applied, _, err := ModerationRestore(stale); err != nil || applied || !flag.IsHidden("social", item.ID) {
		t.Fatalf("stale social restore applied=%t hidden=%t err=%v", applied, flag.IsHidden("social", item.ID), err)
	}
	if applied, transition, err := ModerationRestore(item); err != nil || !applied || transition == "" || flag.IsHidden("social", item.ID) {
		t.Fatalf("current social restore applied=%t transition=%q hidden=%t err=%v", applied, transition, flag.IsHidden("social", item.ID), err)
	}
	addMessage(&Message{ID: "imported-system-story", AuthorID: "_system", Content: "Imported public cache", PostedAt: time.Now()})
	if _, ok := ModerationPublication("imported-system-story"); ok {
		t.Fatal("imported system story entered public-submission moderation")
	}
}
