package images

import (
	"bytes"
	"encoding/base64"
	"testing"
	"time"

	"mu/internal/blob"
	"mu/internal/userdb"
)

func portablePNG(t *testing.T) []byte {
	t.Helper()
	content, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=")
	if err != nil {
		t.Fatal(err)
	}
	return content
}

func TestPrivateImageRestoreBindsOwnerVisibilityAndBlob(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	now := time.Now().UTC().Truncate(time.Second)
	content := portablePNG(t)
	archived := ArchivedImage{Record: userdb.Record{
		ID: "portable-image", Owner: "source", Public: true,
		Data:    map[string]any{"prompt": "Keep this", "file": "images/gen/elsewhere.png"},
		Created: now, Updated: now,
	}, Content: content}
	plan, err := PreparePrivateRestore("destination", []ArchivedImage{archived})
	if err != nil {
		t.Fatal(err)
	}
	if added, err := RestorePrivate(plan); err != nil || added != 1 {
		t.Fatalf("restore = %d, %v", added, err)
	}
	record, err := userdb.Get(ns, "destination", collection, archived.Record.ID)
	if err != nil || record.Owner != "destination" || record.Public || record.Data["file"] != "images/gen/portable-image.png" {
		t.Fatalf("record = %+v, %v", record, err)
	}
	if got, err := blob.Get("images/gen/portable-image.png"); err != nil || !bytes.Equal(got, content) {
		t.Fatalf("blob = %x, %v", got, err)
	}
	if added, err := RestorePrivate(plan); err != nil || added != 0 {
		t.Fatalf("retry = %d, %v", added, err)
	}
}

func TestPrivateImageRestoreRejectsConflictingBlobBeforeRecord(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	now := time.Now().UTC().Truncate(time.Second)
	archived := ArchivedImage{Record: userdb.Record{
		ID: "conflict-image", Data: map[string]any{"prompt": "Keep this"}, Created: now, Updated: now,
	}, Content: portablePNG(t)}
	plan, err := PreparePrivateRestore("destination", []ArchivedImage{archived})
	if err != nil {
		t.Fatal(err)
	}
	if err := blob.Put("images/gen/conflict-image.png", []byte("different"), "image/png"); err != nil {
		t.Fatal(err)
	}
	if added, err := RestorePrivate(plan); err == nil || added != 0 {
		t.Fatalf("conflicting restore = %d, %v", added, err)
	}
	if _, err := userdb.Get(ns, "destination", collection, archived.Record.ID); err == nil {
		t.Fatal("conflicting image record was committed")
	}
}

func TestPreparePrivateImageRestoreRejectsNonImage(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	now := time.Now().UTC().Truncate(time.Second)
	_, err := PreparePrivateRestore("destination", []ArchivedImage{{
		Record:  userdb.Record{ID: "not-image", Data: map[string]any{"prompt": "No"}, Created: now, Updated: now},
		Content: []byte("<html>not an image</html>"),
	}})
	if err == nil {
		t.Fatal("non-image content accepted")
	}
}
