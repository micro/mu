package userdb

import (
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
