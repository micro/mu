package server

import (
	"encoding/json"
	"fmt"
	"io"
	"path"
	"strings"

	"mu/account"
	internalfiles "mu/internal/files"
)

// restoreExportedFiles is the files adapter for a verified account archive.
// The archive's account, owners and share flags are never authority: Restore
// binds everything to destination and makes it private.
func restoreExportedFiles(destination string, archive *account.ImportArchive) (int, error) {
	index, err := archive.Open("files/index.json")
	if err != nil {
		return 0, err
	}
	decoder := json.NewDecoder(io.LimitReader(index, 16<<20))
	decoder.DisallowUnknownFields()
	var metadata []internalfiles.File
	decodeErr := decoder.Decode(&metadata)
	if decodeErr == nil {
		if err := decoder.Decode(new(any)); err != io.EOF {
			decodeErr = fmt.Errorf("invalid trailing file index data")
		}
	}
	closeErr := index.Close()
	if decodeErr != nil {
		return 0, decodeErr
	}
	if closeErr != nil {
		return 0, closeErr
	}
	if len(metadata) > 100000 {
		return 0, fmt.Errorf("file index is too large")
	}
	seen := make(map[string]bool, len(metadata))
	stagedBytes := int64(0)
	for _, item := range metadata {
		if item.ID == "" || seen[item.ID] {
			return 0, fmt.Errorf("duplicate or empty file ID in archive")
		}
		seen[item.ID] = true
		if item.Size < 0 || item.Size > internalfiles.MaxBytes || int64(item.Size) > int64(internalfiles.MaxOwnerBytes)-stagedBytes {
			return 0, fmt.Errorf("archived files exceed the import staging limit")
		}
		stagedBytes += int64(item.Size)
	}
	items := make([]internalfiles.ArchivedFile, 0, len(metadata))
	for _, item := range metadata {
		name := path.Base(strings.TrimSpace(item.Name))
		name = strings.ReplaceAll(name, `\`, "-")
		entry, err := archive.Open("files/" + item.ID + "/" + name)
		if err != nil {
			return 0, fmt.Errorf("file %q is missing from archive: %w", item.ID, err)
		}
		content, readErr := io.ReadAll(io.LimitReader(entry, internalfiles.MaxBytes+1))
		closeErr := entry.Close()
		if readErr != nil {
			return 0, readErr
		}
		if closeErr != nil {
			return 0, closeErr
		}
		if len(content) > internalfiles.MaxBytes {
			return 0, fmt.Errorf("file %q exceeds the import limit", item.ID)
		}
		items = append(items, internalfiles.ArchivedFile{Metadata: item, Content: content})
	}
	return internalfiles.Restore(destination, items)
}
