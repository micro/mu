package apps

import (
	"testing"

	"mu/internal/data"
)

func TestRestoreStoresBindsDestinationRejectsConflictAndRetries(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "restored-app-owner"
	stores := []ArchivedStore{{Slug: "focus-queue", Data: map[string]interface{}{
		"items": []interface{}{map[string]interface{}{"title": "Call supplier", "done": false}},
	}}}
	if err := ValidateStoreRestore(owner, stores); err != nil {
		t.Fatal(err)
	}
	if added, err := RestoreStores(owner, stores); err != nil || added != 1 {
		t.Fatalf("restore = %d, %v", added, err)
	}
	got := loadStore(storeKey("focus-queue", owner))
	if len(got) != 1 {
		t.Fatalf("restored store = %#v", got)
	}
	if added, err := RestoreStores(owner, stores); err != nil || added != 0 {
		t.Fatalf("retry = %d, %v", added, err)
	}
	conflict := []ArchivedStore{{Slug: "focus-queue", Data: map[string]interface{}{"items": "different"}}}
	if err := ValidateStoreRestore(owner, conflict); err == nil {
		t.Fatal("expected destination conflict")
	}
	if got := loadStore(storeKey("focus-queue", owner)); len(got) != 1 {
		t.Fatalf("conflict changed destination: %#v", got)
	}
}

func TestRestoreStoresValidatesEveryStoreBeforeWriting(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "restored-app-atomic"
	stores := []ArchivedStore{
		{Slug: "first-app", Data: map[string]interface{}{"value": "safe"}},
		{Slug: "second-app", Data: map[string]interface{}{"value": make([]byte, MaxStoreValueSize+1)}},
	}
	if added, err := RestoreStores(owner, stores); err == nil || added != 0 {
		t.Fatalf("invalid restore = %d, %v", added, err)
	}
	if _, err := data.LoadFile(storeKey("first-app", owner)); err == nil {
		t.Fatal("restore wrote a store before validation completed")
	}
}
