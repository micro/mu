package images

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"net/http"
	"strings"
	"sync"

	"mu/internal/blob"
	"mu/internal/userdb"
)

// ArchivedImage is one generated-image record and its exported bytes. Account
// import builds these only from an already verified Mu export; this package
// still validates the image pairing and binds it to the authenticated owner.
type ArchivedImage struct {
	Record  userdb.Record
	Content []byte
}

type restoreImage struct {
	record  userdb.Record
	key     string
	content []byte
	mime    string
}

// PrivateRestorePlan is an immutable, owner-bound plan for restoring generated
// images. Keeping the prepared records private prevents a caller from changing
// an ID or blob key between preflight and commit.
type PrivateRestorePlan struct {
	owner  string
	images []restoreImage
}

var restoreMu sync.Mutex

// PreparePrivateRestore validates and remaps an exported generated-image
// collection. Record IDs remain portable unless the source record still exists
// on this server, in which case userdb assigns a stable destination-scoped ID.
// Blob keys are always rebuilt from that destination ID; archive paths and
// public flags are never trusted as authority.
func PreparePrivateRestore(owner string, archived []ArchivedImage) (*PrivateRestorePlan, error) {
	if owner == "" {
		return nil, userdb.ErrAuth
	}
	if len(archived) > userdb.MaxRecords {
		return nil, userdb.ErrFull
	}
	records := make([]userdb.Record, len(archived))
	for i := range archived {
		records[i] = archived[i].Record
	}
	remapped, err := userdb.RemapPrivateRecordIDs(ns, owner, collection, records)
	if err != nil {
		return nil, err
	}
	plan := &PrivateRestorePlan{owner: owner, images: make([]restoreImage, len(archived))}
	for i, item := range archived {
		if len(item.Content) == 0 || len(item.Content) > maxImageBytes {
			return nil, fmt.Errorf("image %q exceeds the restore limit", item.Record.ID)
		}
		mime, ext, err := portableImageFormat(item.Content)
		if err != nil {
			return nil, fmt.Errorf("image %q: %w", item.Record.ID, err)
		}
		record := remapped[i]
		record.Data, err = copyRecordData(record.Data)
		if err != nil {
			return nil, fmt.Errorf("image %q has invalid metadata: %w", item.Record.ID, err)
		}
		key := genPrefix(record.ID) + ext
		record.Data["file"] = key
		plan.images[i] = restoreImage{
			record:  record,
			key:     key,
			content: append([]byte(nil), item.Content...),
			mime:    mime,
		}
	}
	if err := plan.validate(); err != nil {
		return nil, err
	}
	return plan, nil
}

func copyRecordData(in map[string]interface{}) (map[string]interface{}, error) {
	encoded, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	var out map[string]interface{}
	if err := json.Unmarshal(encoded, &out); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("metadata is required")
	}
	return out, nil
}

func portableImageFormat(content []byte) (mime, ext string, err error) {
	mime = strings.ToLower(strings.TrimSpace(strings.SplitN(http.DetectContentType(content), ";", 2)[0]))
	switch mime {
	case "image/png":
		ext = ".png"
	case "image/jpeg":
		ext = ".jpg"
	case "image/gif":
		ext = ".gif"
	case "image/webp":
		return mime, ".webp", nil
	default:
		return "", "", fmt.Errorf("unsupported image contents")
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(content))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || int64(cfg.Width)*int64(cfg.Height) > 100000000 {
		return "", "", fmt.Errorf("invalid or oversized image contents")
	}
	return mime, ext, nil
}

func (p *PrivateRestorePlan) records() []userdb.Record {
	records := make([]userdb.Record, len(p.images))
	for i := range p.images {
		records[i] = p.images[i].record
	}
	return records
}

func (p *PrivateRestorePlan) validate() error {
	if p == nil || p.owner == "" {
		return userdb.ErrAuth
	}
	if err := userdb.ValidateRestorePrivate(ns, p.owner, collection, p.records()); err != nil {
		return err
	}
	for _, item := range p.images {
		if _, err := restorableImageBlob(item); err != nil {
			return err
		}
	}
	return nil
}

func restorableImageBlob(item restoreImage) (primaryExists bool, err error) {
	existing, err := blob.GetPrimary(item.key)
	if err == nil {
		if !bytes.Equal(existing, item.content) {
			return true, fmt.Errorf("image %q conflicts with destination bytes", item.record.ID)
		}
		return true, nil
	}
	if !errors.Is(err, blob.ErrNotFound) {
		return false, fmt.Errorf("check image %q: %w", item.record.ID, err)
	}
	// Object storage may be new while a pre-migration local fallback remains.
	// It must agree with the archive so a later provider outage cannot surface
	// different bytes for the same restored record.
	local, localErr := (blob.Local{}).Get(item.key)
	if localErr == nil && !bytes.Equal(local, item.content) {
		return false, fmt.Errorf("image %q conflicts with local fallback bytes", item.record.ID)
	}
	if localErr != nil && !errors.Is(localErr, blob.ErrNotFound) {
		return false, fmt.Errorf("check local image %q: %w", item.record.ID, localErr)
	}
	return false, nil
}

// RestorePrivate restores every planned blob before committing its private
// metadata batch. Existing identical blobs and records make retries safe. If
// the record commit fails, newly written blobs without a committed record are
// removed so metadata and bytes cannot drift apart.
func RestorePrivate(plan *PrivateRestorePlan) (int, error) {
	restoreMu.Lock()
	defer restoreMu.Unlock()
	if err := plan.validate(); err != nil {
		return 0, err
	}
	written := make([]string, 0, len(plan.images))
	for _, item := range plan.images {
		exists, err := restorableImageBlob(item)
		switch {
		case err != nil:
			rollbackImageBlobs(plan, written)
			return 0, err
		case exists:
			continue
		default:
			if err := blob.PutPrimary(item.key, item.content, item.mime); err != nil {
				rollbackImageBlobs(plan, written)
				return 0, fmt.Errorf("restore image %q: %w", item.record.ID, err)
			}
			written = append(written, item.key)
		}
	}
	added, err := userdb.RestorePrivate(ns, plan.owner, collection, plan.records())
	if err != nil {
		rollbackImageBlobs(plan, written)
		return 0, err
	}
	return added, nil
}

func rollbackImageBlobs(plan *PrivateRestorePlan, written []string) {
	for _, key := range written {
		keep := false
		for _, item := range plan.images {
			if item.key != key {
				continue
			}
			record, err := userdb.Get(ns, plan.owner, collection, item.record.ID)
			keep = err == nil && record.Owner == plan.owner && record.Data["file"] == key
			break
		}
		if !keep {
			_ = blob.DeletePrimary(key)
		}
	}
}
