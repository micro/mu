package userdb

import (
	"errors"
	"testing"
	"time"
)

func TestRestorePrivateRemapsOwnerVisibilityAndRetries(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	now := time.Now().UTC().Truncate(time.Second)
	archived := Record{ID: "source-id", Owner: "source", Public: true, Data: map[string]any{"text": "mine", "count": 5}, Created: now, Updated: now}
	if n, err := RestorePrivate("restore", "destination", "items", []Record{archived}); err != nil || n != 1 {
		t.Fatalf("restore: %d %v", n, err)
	}
	got, err := Get("restore", "destination", "items", archived.ID)
	if err != nil || got.Owner != "destination" || got.Public || got.Data["text"] != "mine" || !got.Created.Equal(now) {
		t.Fatalf("restored record: %+v %v", got, err)
	}
	if _, err := Get("restore", "", "items", archived.ID); err == nil {
		t.Fatal("archive public flag was trusted")
	}
	if n, err := RestorePrivate("restore", "destination", "items", []Record{archived}); err != nil || n != 0 {
		t.Fatalf("retry: %d %v", n, err)
	}
}

func TestRestorePrivateRejectsBatchConflictWithoutChanges(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	now := time.Now().UTC().Truncate(time.Second)
	existing := Record{ID: "existing", Data: map[string]any{"text": "kept"}, Created: now, Updated: now}
	if _, err := RestorePrivate("restore", "destination", "items", []Record{existing}); err != nil {
		t.Fatal(err)
	}
	addition := Record{ID: "addition", Data: map[string]any{"text": "new"}, Created: now, Updated: now}
	conflict := existing
	conflict.Data = map[string]any{"text": "changed"}
	if _, err := RestorePrivate("restore", "destination", "items", []Record{addition, conflict}); err == nil {
		t.Fatal("conflicting batch accepted")
	}
	if _, err := Get("restore", "destination", "items", addition.ID); err == nil {
		t.Fatal("partial batch was committed")
	}
	got, err := Get("restore", "destination", "items", existing.ID)
	if err != nil || got.Data["text"] != "kept" {
		t.Fatalf("existing record changed: %+v %v", got, err)
	}
}

func TestValidateRestorePrivateDoesNotChangeCollection(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	now := time.Now().UTC().Truncate(time.Second)
	records := []Record{{ID: "preflight-record", Data: map[string]interface{}{"title": "Private"}, Created: now, Updated: now}}
	if err := ValidateRestorePrivate("apps/preflight", "destination", "items", records); err != nil {
		t.Fatal(err)
	}
	if _, err := Get("apps/preflight", "destination", "items", "preflight-record"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("preflight changed collection: %v", err)
	}
	if added, err := RestorePrivate("apps/preflight", "destination", "items", records); err != nil || added != 1 {
		t.Fatalf("restore = %d, %v", added, err)
	}
}

func TestValidateRestorePrivateLimitCountsOnlyNewRecords(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	now := time.Now().UTC().Truncate(time.Second)
	existing := Record{ID: "existing", Data: map[string]interface{}{"title": "Existing"}, Created: now, Updated: now}
	if added, err := RestorePrivate("restore", "destination", "limited", []Record{existing}); err != nil || added != 1 {
		t.Fatalf("seed = %d, %v", added, err)
	}
	if err := ValidateRestorePrivateLimit("restore", "destination", "limited", []Record{existing}, 1); err != nil {
		t.Fatalf("matching retry rejected: %v", err)
	}
	addition := Record{ID: "addition", Data: map[string]interface{}{"title": "New"}, Created: now, Updated: now}
	if err := ValidateRestorePrivateLimit("restore", "destination", "limited", []Record{addition}, 1); !errors.Is(err, ErrFull) {
		t.Fatalf("capacity result = %v", err)
	}
	if added, err := RestorePrivateLimit("restore", "destination", "limited", []Record{addition}, 1); added != 0 || !errors.Is(err, ErrFull) {
		t.Fatalf("capacity restore = %d, %v", added, err)
	}
	if _, err := Get("restore", "destination", "limited", addition.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("capacity preflight changed collection: %v", err)
	}
}

func TestRemapPrivateRecordIDsIsStableAndDestinationScoped(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	now := time.Now().UTC().Truncate(time.Second)
	source := []Record{{ID: "source-record", Data: map[string]interface{}{"title": "Private"}, Created: now, Updated: now}}
	if added, err := RestorePrivate("apps/planner", "source", "items", source); err != nil || added != 1 {
		t.Fatalf("source = %d, %v", added, err)
	}
	first, err := RemapPrivateRecordIDs("apps/planner", "destination", "items", source)
	if err != nil {
		t.Fatal(err)
	}
	retry, err := RemapPrivateRecordIDs("apps/planner", "destination", "items", source)
	if err != nil {
		t.Fatal(err)
	}
	other, err := RemapPrivateRecordIDs("apps/planner", "other", "items", source)
	if err != nil {
		t.Fatal(err)
	}
	if first[0].ID == source[0].ID || first[0].ID != retry[0].ID || first[0].ID == other[0].ID || source[0].ID != "source-record" {
		t.Fatalf("unexpected remap: source=%q first=%q retry=%q other=%q", source[0].ID, first[0].ID, retry[0].ID, other[0].ID)
	}
	if added, err := RestorePrivate("apps/planner", "destination", "items", first); err != nil || added != 1 {
		t.Fatalf("destination = %d, %v", added, err)
	}
	if err := Delete("apps/planner", "source", "items", source[0].ID); err != nil {
		t.Fatal(err)
	}
	afterSourceDeletion, err := RemapPrivateRecordIDs("apps/planner", "destination", "items", source)
	if err != nil || afterSourceDeletion[0].ID != first[0].ID {
		t.Fatalf("retry mapping changed after source deletion: %+v %v", afterSourceDeletion, err)
	}
	if added, err := RestorePrivate("apps/planner", "destination", "items", afterSourceDeletion); err != nil || added != 0 {
		t.Fatalf("retry after source deletion = %d, %v", added, err)
	}
	portable, err := RemapPrivateRecordIDs("apps/fresh", "destination", "items", source)
	if err != nil || portable[0].ID != source[0].ID {
		t.Fatalf("portable ID changed without a collision: %+v %v", portable, err)
	}
}
