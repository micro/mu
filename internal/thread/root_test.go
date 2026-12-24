package thread

import (
	"sync"
	"testing"
)

func TestRootIsAccountScopedStableAndIndependent(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	const owner = "root-owner"
	existing := Open(owner, WebClient, "existing-chat")

	root := Root(owner)
	if root == nil || !root.Root || root.ID == existing.ID {
		t.Fatal("account root was not created independently from an existing chat")
	}
	if got := Root(owner); got == nil || got.ID != root.ID {
		t.Fatal("account root identity changed")
	}
	if got := Root("another-owner"); got == nil || got.ID == root.ID {
		t.Fatal("root identity was shared across accounts")
	}
	if Get("another-owner", root.ID) != nil {
		t.Fatal("account root was visible to another account")
	}
	if err := Merge(owner, root.ID, existing.ID, nil, nil); err == nil {
		t.Fatal("root conversation was merged into an existing chat")
	}
}

func TestRootConcurrentCreationReloadAndDeletion(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	const owner = "root-concurrent-owner"
	const count = 32
	ids := make(chan string, count)
	var workers sync.WaitGroup
	for i := 0; i < count; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			ids <- Root(owner).ID
		}()
	}
	workers.Wait()
	close(ids)

	id := ""
	for got := range ids {
		if id == "" {
			id = got
		}
		if got != id {
			t.Fatalf("concurrent root IDs differ: %q and %q", got, id)
		}
	}
	if err := Flush(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", t.TempDir())
	Load()
	t.Setenv("HOME", home)
	Load()
	if got := Root(owner); got == nil || got.ID != id {
		t.Fatal("root identity did not survive reload")
	}
	Delete(owner, id)
	if got := Root(owner); got == nil || got.ID == id {
		t.Fatal("deleting the root did not allow a new root")
	}
}

func TestImportedRootRemainsHistorical(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "root-import-owner"
	source := Root("root-export-owner")
	archive := Export("root-export-owner")
	if len(archive) != 1 || !archive[0].Thread.Root {
		t.Fatal("root identity was not included in its source transcript")
	}
	plan, err := PreparePrivateRestore(owner, archive)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := RestorePrivate(plan); err != nil {
		t.Fatal(err)
	}
	imported := List(owner, 0)
	if len(imported) != 1 || imported[0].ID == source.ID || imported[0].Root {
		t.Fatal("imported transcript inherited the account root association")
	}
	if root := Root(owner); root == nil || root.ID == imported[0].ID {
		t.Fatal("imported transcript became the account root")
	}
}
