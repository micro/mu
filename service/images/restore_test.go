package images

import (
	"bytes"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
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

func TestPreparePrivateImageRestoreRejectsMissingMetadata(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	now := time.Now().UTC().Truncate(time.Second)
	_, err := PreparePrivateRestore("destination", []ArchivedImage{{
		Record:  userdb.Record{ID: "missing-metadata", Created: now, Updated: now},
		Content: portablePNG(t),
	}})
	if err == nil {
		t.Fatal("missing image metadata accepted")
	}
}

func TestPreparePrivateImageRestoreFailsClosedOnObjectStoreOutage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "provider unavailable", http.StatusServiceUnavailable)
	}))
	defer server.Close()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("S3_ENDPOINT", server.URL)
	t.Setenv("S3_BUCKET", "bucket")
	t.Setenv("S3_REGION", "test")
	t.Setenv("S3_ACCESS_KEY_ID", "access")
	t.Setenv("S3_SECRET_ACCESS_KEY", "secret")
	now := time.Now().UTC().Truncate(time.Second)
	content := portablePNG(t)
	key := "images/gen/provider-outage.png"
	if err := (blob.Local{}).Put(key, content, "image/png"); err != nil {
		t.Fatal(err)
	}
	_, err := PreparePrivateRestore("destination", []ArchivedImage{{
		Record:  userdb.Record{ID: "provider-outage", Data: map[string]any{"prompt": "No overwrite"}, Created: now, Updated: now},
		Content: content,
	}})
	if err == nil {
		t.Fatal("object-store outage was treated as a missing blob")
	}
	if _, getErr := userdb.Get(ns, "destination", collection, "provider-outage"); getErr == nil {
		t.Fatal("record was committed during object-store outage")
	}
}
