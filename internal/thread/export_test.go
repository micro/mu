package thread

import "testing"

func TestExportDetachesConversationParties(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	current := Open("owner", "mail", "message-key")
	if current == nil {
		t.Fatal("thread was not opened")
	}
	Join("owner", current.ID, Party{Kind: RolePerson, Key: "sender@example.test"})

	snapshot := Export("owner")
	if len(snapshot) != 1 || len(snapshot[0].Thread.Parties) != 1 || snapshot[0].Thread.Parties[0].Name != "" {
		t.Fatalf("snapshot = %#v", snapshot)
	}
	Join("owner", current.ID, Party{Kind: RolePerson, Key: "sender@example.test", Name: "Learned later"})
	if snapshot[0].Thread.Parties[0].Name != "" {
		t.Fatal("exported party aliases the live thread")
	}
	if got := Get("owner", current.ID); got == nil || got.Parties[0].Name != "Learned later" {
		t.Fatalf("live thread = %#v", got)
	}
}
