package files

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"mu/internal/blob"
	"mu/internal/userdb"
)

var restoreFileID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
var restoreMu sync.Mutex

// ArchivedFile pairs verified export metadata with its checked archive bytes.
// Owner, URL and Public in Metadata are informational and never trusted.
type ArchivedFile struct {
	Metadata File
	Content  []byte
}

// Restore imports files for an authenticated destination while preserving IDs
// so durable references remain useful. Imported shares always start private.
// Validation and conflict checks finish before bytes or records are changed;
// failures roll back newly written blobs.
func Restore(owner string, archived []ArchivedFile) (int, error) {
	if owner == "" {
		return 0, fmt.Errorf("destination account required")
	}
	// Keep preflight, deterministic blob writes, the metadata commit and any
	// rollback in one critical section. Otherwise two retries can both pass
	// preflight and one rollback can delete the other's successfully committed
	// blob. Imports are rare, so a process-wide lock is deliberately simpler
	// and safer than a lifecycle-managed per-owner lock map.
	restoreMu.Lock()
	defer restoreMu.Unlock()
	seen := make(map[string]bool, len(archived))
	records := make([]userdb.Record, 0, len(archived))
	contents := make(map[string]ArchivedFile, len(archived))
	currentBytes := 0
	err := userdb.ExportOwnerEach(owner, func(collection userdb.ExportCollection) error {
		if collection.Namespace != ns || collection.Collection != collectionName() {
			return nil
		}
		for _, record := range collection.Records {
			currentBytes += toFile(owner, record.ID, record.Data, record.Public).Size
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	addedBytes := 0
	for _, item := range archived {
		m := item.Metadata
		if !restoreFileID.MatchString(m.ID) || m.Name != cleanName(m.Name) || m.Name == "" || len(item.Content) > MaxBytes || m.Size != len(item.Content) || m.Created.IsZero() {
			return 0, fmt.Errorf("invalid archived file")
		}
		if seen[m.ID] {
			return 0, fmt.Errorf("duplicate archived file %q", m.ID)
		}
		seen[m.ID] = true
		digest := sha256.Sum256(item.Content)
		checksum := hex.EncodeToString(digest[:])
		if !strings.EqualFold(checksum, m.Checksum) {
			return 0, fmt.Errorf("archived file %q checksum mismatch", m.ID)
		}
		destinationID := restoredFileID(owner, m.ID)
		data := map[string]any{
			"name": m.Name, "type": m.Type, "size": m.Size,
			"checksum": checksum, "created": m.Created.UTC().Format(time.RFC3339),
		}
		record := userdb.Record{ID: destinationID, Data: data, Created: m.Created, Updated: m.Created}
		if existing, getErr := userdb.Get(ns, owner, collectionName(), destinationID); getErr == nil {
			got := toFile(owner, existing.ID, existing.Data, existing.Public)
			if existing.Public || got.Name != m.Name || got.Type != m.Type || got.Size != m.Size || !strings.EqualFold(got.Checksum, checksum) || !got.Created.Equal(m.Created) {
				return 0, fmt.Errorf("archived file %q conflicts with destination", m.ID)
			}
			existingBytes, readErr := blob.Get(BlobKey(owner, destinationID))
			if readErr != nil || !bytes.Equal(existingBytes, item.Content) {
				return 0, fmt.Errorf("archived file %q conflicts with destination contents", m.ID)
			}
			continue
		}
		addedBytes += len(item.Content)
		contents[destinationID] = item
		records = append(records, record)
	}
	if currentBytes+addedBytes > MaxOwnerBytes {
		return 0, fmt.Errorf("import would exceed the destination file limit")
	}
	written := make([]string, 0, len(records))
	rollback := func() {
		for _, id := range written {
			_ = blob.Delete(BlobKey(owner, id))
		}
	}
	for _, record := range records {
		item := contents[record.ID]
		if err := blob.Put(BlobKey(owner, record.ID), item.Content, item.Metadata.Type); err != nil {
			rollback()
			return 0, err
		}
		written = append(written, record.ID)
	}
	added, err := userdb.RestorePrivate(ns, owner, collectionName(), records)
	if err != nil {
		rollback()
		return 0, err
	}
	return added, nil
}

// Small helpers keep store identifiers and timestamp encoding single-sourced
// without exporting implementation constants from this package.
func collectionName() string { return collection }

// restoredFileID makes import retries stable without trusting an archive ID as
// a globally free destination key. The mapping is scoped to the authenticated
// destination, so importing into another account cannot collide with or take
// over the source account's file record on the same server.
func restoredFileID(owner, sourceID string) string {
	digest := sha256.Sum256([]byte("files\x00" + owner + "\x00" + sourceID))
	return hex.EncodeToString(digest[:])
}
