package userdb

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"

	"mu/internal/data"
	"mu/internal/event"
)

var restoreRecordID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

// RemapPrivateRecordIDs preserves portable record IDs unless an account that
// still exists on this server already owns one in the collection. Collisions
// receive stable destination-scoped IDs so a same-server account move cannot
// take over the source record. App payloads are left untouched.
func RemapPrivateRecordIDs(ns, owner, collection string, imported []Record) ([]Record, error) {
	if owner == "" {
		return nil, ErrAuth
	}
	k, err := key(ns, collection)
	if err != nil {
		return nil, err
	}
	mu.Lock()
	current, err := loadChecked(k)
	mu.Unlock()
	if err != nil {
		return nil, err
	}
	out := make([]Record, len(imported))
	seen := make(map[string]bool, len(imported))
	for i, source := range imported {
		if !restoreRecordID.MatchString(source.ID) || seen[source.ID] {
			return nil, fmt.Errorf("invalid or duplicate archived record ID")
		}
		seen[source.ID] = true
		out[i] = source
		digest := sha256.Sum256([]byte("userdb\x00" + ns + "\x00" + collection + "\x00" + owner + "\x00" + source.ID))
		mappedID := hex.EncodeToString(digest[:])
		for _, existing := range current {
			if existing.ID == mappedID && existing.Owner == owner {
				out[i].ID = mappedID
				break
			}
		}
		if out[i].ID == mappedID {
			continue
		}
		for _, existing := range current {
			if existing.ID != source.ID || existing.Owner == owner {
				continue
			}
			out[i].ID = mappedID
			break
		}
	}
	return out, nil
}

// RestorePrivate merges records from a checked account archive into an
// authenticated destination account. Archive ownership and visibility are
// deliberately ignored: imported records belong to owner and start private.
// Matching records make retries safe; any conflict rejects the whole batch.
// This is an internal recovery primitive, not an SDK or service operation.
func RestorePrivate(ns, owner, collection string, imported []Record) (int, error) {
	return RestorePrivateLimit(ns, owner, collection, imported, MaxRecords)
}

// RestorePrivateLimit repeats a product-level capacity check under the same
// lock as the merge. A successful preflight cannot be invalidated by an
// ordinary write that lands before the archive is committed.
func RestorePrivateLimit(ns, owner, collection string, imported []Record, limit int) (int, error) {
	if owner == "" {
		return 0, ErrAuth
	}
	if limit < 1 || limit > MaxRecords {
		return 0, ErrFull
	}
	k, err := key(ns, collection)
	if err != nil {
		return 0, err
	}
	mu.Lock()
	defer mu.Unlock()
	current, err := loadChecked(k)
	if err != nil {
		return 0, err
	}
	next, added, err := planPrivateRestore(owner, current, imported)
	if err != nil {
		return 0, err
	}
	owned := 0
	for _, record := range next {
		if record.Owner == owner {
			owned++
		}
	}
	if owned > limit {
		return 0, ErrFull
	}
	if len(added) == 0 {
		return 0, nil
	}
	facts := make([]event.Record, 0, len(added))
	for _, rec := range added {
		facts = append(facts, recordEvent(ns, collection, rec, "created"))
	}
	if err := data.CommitJSON(k, next, facts...); err != nil {
		return 0, err
	}
	return len(added), nil
}

// ValidateRestorePrivate applies the same shape, conflict and quota checks as
// RestorePrivate without changing the collection. Account import uses it to
// preflight every app collection before it starts committing independent
// stores. RestorePrivate repeats the checks under the lock because an ordinary
// app write may occur between preflight and restore.
func ValidateRestorePrivate(ns, owner, collection string, imported []Record) error {
	return ValidateRestorePrivateLimit(ns, owner, collection, imported, MaxRecords)
}

// ValidateRestorePrivateLimit applies the restore checks with a product-level
// capacity lower than the shared store maximum. Matching records do not count
// twice, so a safe retry remains valid at the limit.
func ValidateRestorePrivateLimit(ns, owner, collection string, imported []Record, limit int) error {
	if owner == "" {
		return ErrAuth
	}
	if limit < 1 || limit > MaxRecords {
		return ErrFull
	}
	k, err := key(ns, collection)
	if err != nil {
		return err
	}
	mu.Lock()
	defer mu.Unlock()
	current, err := loadChecked(k)
	if err != nil {
		return err
	}
	next, _, err := planPrivateRestore(owner, current, imported)
	if err != nil {
		return err
	}
	owned := 0
	for _, record := range next {
		if record.Owner == owner {
			owned++
		}
	}
	if owned > limit {
		return ErrFull
	}
	return nil
}

func planPrivateRestore(owner string, current, imported []Record) ([]Record, []Record, error) {
	next := append([]Record(nil), current...)
	seen := make(map[string]bool, len(imported))
	added := make([]Record, 0, len(imported))
	owned := 0
	for _, rec := range current {
		if rec.Owner == owner {
			owned++
		}
	}
	for _, source := range imported {
		if !restoreRecordID.MatchString(source.ID) || len(source.Data) == 0 || source.Created.IsZero() || source.Updated.IsZero() || source.Updated.Before(source.Created) {
			return nil, nil, fmt.Errorf("invalid archived record")
		}
		encoded, err := json.Marshal(source.Data)
		if err != nil || len(encoded) > MaxRecordSize {
			return nil, nil, ErrTooLarge
		}
		var normalized map[string]interface{}
		if err := json.Unmarshal(encoded, &normalized); err != nil || len(normalized) == 0 {
			return nil, nil, ErrNoData
		}
		if seen[source.ID] {
			return nil, nil, fmt.Errorf("duplicate archived record %q", source.ID)
		}
		seen[source.ID] = true
		restored := Record{
			ID: source.ID, Owner: owner, Public: false, Data: normalized,
			Created: source.Created, Updated: source.Updated,
		}
		identical := false
		for _, existing := range current {
			if existing.ID != restored.ID {
				continue
			}
			if existing.Owner != owner || existing.Public || !existing.Created.Equal(restored.Created) ||
				!existing.Updated.Equal(restored.Updated) || !reflect.DeepEqual(existing.Data, restored.Data) {
				return nil, nil, fmt.Errorf("archived record %q conflicts with destination", restored.ID)
			}
			identical = true
			break
		}
		if identical {
			continue
		}
		if owned+len(added) >= MaxRecords {
			return nil, nil, ErrFull
		}
		next = append(next, restored)
		added = append(added, restored)
	}
	return next, added, nil
}
