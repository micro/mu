package contacts

import (
	"testing"
	"time"

	"mu/internal/userdb"
)

func TestPrivateContactRestoreRemapsOwnershipAndIndexes(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	now := time.Now().UTC().Truncate(time.Second)
	exported := userdb.ExportCollection{Namespace: ns, Collection: collection, Records: []userdb.Record{{
		ID: "contact-one", Owner: "source", Public: true,
		Data:    map[string]interface{}{"name": "Sarah", "email": "sarah@example.test", "note": "Plumber"},
		Created: now, Updated: now,
	}}}
	records, err := PreparePrivateRestore("destination", exported)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidatePrivateRestore("destination", records); err != nil {
		t.Fatal(err)
	}
	if added, err := RestorePrivate("destination", records); err != nil || added != 1 {
		t.Fatalf("restore = %d, %v", added, err)
	}
	got := List("destination")
	if len(got) != 1 || got[0].Owner != "destination" || got[0].Name != "Sarah" {
		t.Fatalf("contacts = %#v", got)
	}
	rec, err := userdb.Get(ns, "", collection, got[0].ID)
	if err == nil || rec != nil {
		t.Fatal("restored contact became public")
	}
	if added, err := RestorePrivate("destination", records); err != nil || added != 0 {
		t.Fatalf("retry = %d, %v", added, err)
	}
}

func TestPreparePrivateContactRestoreRejectsUnknownFields(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	now := time.Now().UTC()
	_, err := PreparePrivateRestore("destination", userdb.ExportCollection{Namespace: ns, Collection: collection, Records: []userdb.Record{{
		ID: "contact-one", Data: map[string]interface{}{"name": "Sarah", "token": "not contact data"}, Created: now, Updated: now,
	}}})
	if err == nil {
		t.Fatal("unknown contact field accepted")
	}
}
