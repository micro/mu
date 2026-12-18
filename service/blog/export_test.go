package blog

import "testing"

func TestPostsOwnedByIDNeverUsesEditableDisplayName(t *testing.T) {
	mutex.Lock()
	before := posts
	owned := &Post{ID: "owned", AuthorID: "owner", Author: "Same name", Private: true, Content: "MINE"}
	legacy := &Post{ID: "legacy", Author: "Same name", Private: true, Content: "NOT-MINE"}
	foreign := &Post{ID: "foreign", AuthorID: "other", Author: "Same name", Private: true, Content: "NOT-MINE-EITHER"}
	posts = []*Post{owned, legacy, foreign}
	mutex.Unlock()
	defer func() {
		mutex.Lock()
		posts = before
		mutex.Unlock()
	}()

	got := PostsOwnedByID("owner")
	if len(got) != 1 || got[0].ID != owned.ID {
		t.Fatalf("owned posts = %#v", got)
	}
	got[0].Content = "changed copy"
	if owned.Content != "MINE" {
		t.Fatal("export returned mutable store pointer")
	}
}
