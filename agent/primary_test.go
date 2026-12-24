package agent

import (
	"sync"
	"testing"

	"mu/internal/thread"
)

func TestPrimaryConversationIdentity(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	owner := "primary-owner"
	existing := thread.Open(owner, thread.WebClient, "existing-chat")
	if primaryConversation(owner) != nil {
		t.Fatal("an existing chat became primary")
	}

	const count = 32
	ids := make(chan string, count)
	var wg sync.WaitGroup
	for i := 0; i < count; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ids <- openPrimaryConversation(owner).ID
		}()
	}
	wg.Wait()
	close(ids)
	id := ""
	for got := range ids {
		if id == "" {
			id = got
		}
		if got != id || got == existing.ID {
			t.Fatalf("primary identity = %q, want %q distinct from existing", got, id)
		}
	}
	if other := openPrimaryConversation("another-owner"); other.ID == id {
		t.Fatal("different accounts share a primary")
	}
	if thread.Get("another-owner", id) != nil {
		t.Fatal("primary visible to another account")
	}
	if err := thread.Flush(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", t.TempDir())
	thread.Load()
	t.Setenv("HOME", home)
	thread.Load()
	if got := primaryConversation(owner); got == nil || got.ID != id {
		t.Fatal("primary identity did not survive reload")
	}
	thread.Delete(owner, id)
	if primaryConversation(owner) != nil || openPrimaryConversation(owner).ID == id {
		t.Fatal("deleting primary did not allow a fresh conversation")
	}
}
