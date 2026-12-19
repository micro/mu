package flagged

import (
	"testing"

	"mu/internal/flag"
	"mu/service/blog"
)

func TestReferenceReviewRejectsStaleRevision(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	blog.Load()
	post, err := blog.CreatePostRecord("Safety test", "This deliberately contains fuck for the deterministic moderation boundary.", "Owner", "moderation-owner", "", false)
	if err != nil {
		t.Fatal(err)
	}
	item, ok := blog.ModerationPublication("post", post.ID)
	if !ok {
		t.Fatal("public post missing")
	}
	judgeReference("post", post.ID, item.Owner, "stale-revision")
	if flag.IsHidden("post", post.ID) {
		t.Fatal("stale review hid current content")
	}
	judgeReference("post", post.ID, item.Owner, item.Revision)
	if !flag.IsHidden("post", post.ID) {
		t.Fatal("current deterministic violation was not reversibly hidden")
	}
}
