package blog

import (
	"testing"
	"time"

	"mu/internal/auth"
	"mu/internal/flag"
)

func TestModerationPublicationUsesSavedIdentityAndPublicParent(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	mutex.Lock()
	oldPosts, oldMap, oldComments := posts, postsMap, comments
	posts, postsMap, comments = nil, map[string]*Post{}, nil
	mutex.Unlock()
	t.Cleanup(func() {
		mutex.Lock()
		posts, postsMap, comments = oldPosts, oldMap, oldComments
		mutex.Unlock()
	})

	private, err := CreatePostRecord("Private", "This belongs only to its author.", "Owner", "owner", "", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := ModerationPublication("post", private.ID); ok {
		t.Fatal("private draft entered public moderation")
	}
	privateComment, err := CreateComment(private.ID, "Private reply", "Owner", "owner")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := ModerationPublication("comment", privateComment.ID); ok {
		t.Fatal("comment on a private draft entered public moderation")
	}

	public, err := CreatePostRecord("Public", "This is the exact public record that was saved.", "Owner", "owner", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if public.ID == "" || public.CreatedAt.After(time.Now()) {
		t.Fatal("missing canonical post identity")
	}
	item, ok := ModerationPublication("post", public.ID)
	if !ok || item.ID != public.ID || item.Owner != "owner" || item.Text != public.Content || item.Revision != postPublicationRevision(public) {
		t.Fatalf("wrong public post reference: %#v", item)
	}
	if hidden, _, err := ModerationHide(item, "OPERATOR_REVIEW"); err != nil || !hidden {
		t.Fatalf("hide public post: hidden=%t err=%v", hidden, err)
	}
	if err := UpdatePost(public.ID, public.Title, "This is the revised exact public record that was saved.", public.Tags, false); err != nil {
		t.Fatal(err)
	}
	if applied, _, err := ModerationRestore(item); err != nil || applied || !flag.IsHidden("post", public.ID) {
		t.Fatalf("stale post restore applied=%t hidden=%t err=%v", applied, flag.IsHidden("post", public.ID), err)
	}
	item, ok = ModerationPublication("post", public.ID)
	if !ok {
		t.Fatal("revised public post disappeared")
	}
	if applied, transition, err := ModerationRestore(item); err != nil || !applied || transition == "" || flag.IsHidden("post", public.ID) {
		t.Fatalf("current post restore applied=%t transition=%q hidden=%t err=%v", applied, transition, flag.IsHidden("post", public.ID), err)
	}
	comment, err := CreateComment(public.ID, "A public reply", "Reader", "reader")
	if err != nil {
		t.Fatal(err)
	}
	item, ok = ModerationPublication("comment", comment.ID)
	if !ok || item.ID != comment.ID || item.Owner != "reader" || item.Text != comment.Content {
		t.Fatalf("wrong public comment reference: %#v", item)
	}
	if hidden, _, err := ModerationHide(item, "OPERATOR_REVIEW"); err != nil || !hidden {
		t.Fatalf("hide public comment: hidden=%t err=%v", hidden, err)
	}
	staleComment := item
	staleComment.Revision = "stale"
	if applied, _, err := ModerationRestore(staleComment); err != nil || applied || !flag.IsHidden("comment", comment.ID) {
		t.Fatalf("stale comment restore applied=%t hidden=%t err=%v", applied, flag.IsHidden("comment", comment.ID), err)
	}
	if applied, transition, err := ModerationRestore(item); err != nil || !applied || transition == "" || flag.IsHidden("comment", comment.ID) {
		t.Fatalf("current comment restore applied=%t transition=%q hidden=%t err=%v", applied, transition, flag.IsHidden("comment", comment.ID), err)
	}
	if err := UpdatePost(public.ID, public.Title, public.Content, public.Tags, true); err != nil {
		t.Fatal(err)
	}
	if _, ok := ModerationPublication("post", public.ID); ok {
		t.Fatal("withdrawn post remained reviewable")
	}
	if _, ok := ModerationPublication("comment", comment.ID); ok {
		t.Fatal("comment remained reviewable after parent withdrawal")
	}
}

func TestNewAccountQueueExcludesPrivatePosts(t *testing.T) {
	auth.SetAccountForTest(&auth.Account{ID: "new-account", Created: time.Now()})
	defer auth.RemoveAccountForTest("new-account")
	mutex.Lock()
	old := posts
	posts = []*Post{{ID: "private-new", AuthorID: "new-account", Private: true}, {ID: "public-new", AuthorID: "new-account"}}
	mutex.Unlock()
	t.Cleanup(func() { mutex.Lock(); posts = old; mutex.Unlock() })
	items := PostsByNewAccounts()
	foundPublic := false
	for _, item := range items {
		if item.ID == "private-new" {
			t.Fatal("private post appeared in new-account moderation queue")
		}
		foundPublic = foundPublic || item.ID == "public-new"
	}
	if !foundPublic {
		t.Fatal("public new-account post missing from moderation queue")
	}
}

func TestRemovePostUnlockedUsesIdentityAfterSort(t *testing.T) {
	failed := &Post{ID: "failed", CreatedAt: time.Now()}
	newer := &Post{ID: "newer", CreatedAt: failed.CreatedAt.Add(time.Hour)}
	mutex.Lock()
	oldPosts, oldMap := posts, postsMap
	posts = []*Post{newer, failed}
	postsMap = map[string]*Post{newer.ID: newer, failed.ID: failed}
	mutex.Unlock()
	t.Cleanup(func() {
		mutex.Lock()
		posts, postsMap = oldPosts, oldMap
		mutex.Unlock()
	})

	mutex.Lock()
	removePostUnlocked(failed.ID)
	wrong := len(posts) != 1 || posts[0].ID != newer.ID || postsMap[newer.ID] == nil || postsMap[failed.ID] != nil
	mutex.Unlock()
	if wrong {
		t.Fatal("removed the wrong post after sorting")
	}
}
