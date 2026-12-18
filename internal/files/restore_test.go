package files

import (
	"crypto/sha256"
	"encoding/hex"
	"sync"
	"testing"
	"time"
)

func archivedFile(id, owner, name, content string, public bool, created time.Time) ArchivedFile {
	digest := sha256.Sum256([]byte(content))
	return ArchivedFile{
		Metadata: File{
			ID: id, Owner: owner, Name: name, Type: "text/plain", Size: len(content),
			Checksum: hex.EncodeToString(digest[:]), Public: public, Created: created,
		},
		Content: []byte(content),
	}
}

func TestRestoreFilesSerializesIdenticalConcurrentRetries(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	item := archivedFile("source-file", "source", "note.txt", "private contents", true, time.Now().UTC().Truncate(time.Second))
	start := make(chan struct{})
	errs := make(chan error, 12)
	var wg sync.WaitGroup
	for i := 0; i < cap(errs); i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := Restore("destination", []ArchivedFile{item})
			errs <- err
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent retry: %v", err)
		}
	}
	_, content, err := Get("destination", restoredFileID("destination", item.Metadata.ID))
	if err != nil || string(content) != "private contents" {
		t.Fatalf("committed file lost after retry: %q %v", content, err)
	}
}

func TestRestoreFilesRemapsOwnerMakesPrivateAndRetries(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	created := time.Now().UTC().Truncate(time.Second)
	item := archivedFile("source-file", "source", "note.txt", "private contents", true, created)
	if n, err := Restore("destination", []ArchivedFile{item}); err != nil || n != 1 {
		t.Fatalf("restore: %d %v", n, err)
	}
	destinationID := restoredFileID("destination", item.Metadata.ID)
	metadata, content, err := Get("destination", destinationID)
	if err != nil || metadata.Owner != "destination" || metadata.Public || metadata.Name != "note.txt" || string(content) != "private contents" || !metadata.Created.Equal(created) {
		t.Fatalf("restored file: %+v %q %v", metadata, content, err)
	}
	if _, _, err := Get("", destinationID); err == nil {
		t.Fatal("archive public flag was trusted")
	}
	if n, err := Restore("destination", []ArchivedFile{item}); err != nil || n != 0 {
		t.Fatalf("retry: %d %v", n, err)
	}
}

func TestRestoreFilesRejectsConflictBeforeWriting(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	created := time.Now().UTC().Truncate(time.Second)
	first := archivedFile("same-id", "source", "first.txt", "first", false, created)
	if _, err := Restore("destination", []ArchivedFile{first}); err != nil {
		t.Fatal(err)
	}
	addition := archivedFile("new-id", "source", "new.txt", "new", false, created)
	conflict := archivedFile("same-id", "source", "changed.txt", "changed", false, created)
	if _, err := Restore("destination", []ArchivedFile{addition, conflict}); err == nil {
		t.Fatal("conflicting batch accepted")
	}
	if _, _, err := Get("destination", restoredFileID("destination", addition.Metadata.ID)); err == nil {
		t.Fatal("partial file batch was written")
	}
	metadata, content, err := Get("destination", restoredFileID("destination", first.Metadata.ID))
	if err != nil || metadata.Name != "first.txt" || string(content) != "first" {
		t.Fatalf("existing file changed: %+v %q %v", metadata, content, err)
	}
}

func TestRestoreFilesRejectsChecksumAndDuplicate(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	created := time.Now().UTC().Truncate(time.Second)
	item := archivedFile("source-file", "source", "note.txt", "contents", false, created)
	bad := item
	bad.Metadata.Checksum = "00"
	if _, err := Restore("destination", []ArchivedFile{bad}); err == nil {
		t.Fatal("bad checksum accepted")
	}
	if _, err := Restore("destination", []ArchivedFile{item, item}); err == nil {
		t.Fatal("duplicate archived file accepted")
	}
}
