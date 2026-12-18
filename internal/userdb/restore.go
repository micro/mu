package userdb

import (
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"

	"mu/internal/data"
	"mu/internal/event"
)

var restoreRecordID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

// RestorePrivate merges records from a checked account archive into an
// authenticated destination account. Archive ownership and visibility are
// deliberately ignored: imported records belong to owner and start private.
// Matching records make retries safe; any conflict rejects the whole batch.
// This is an internal recovery primitive, not an SDK or service operation.
func RestorePrivate(ns, owner, collection string, imported []Record) (int, error) {
	if owner == "" {
		return 0, ErrAuth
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
			return 0, fmt.Errorf("invalid archived record")
		}
		encoded, err := json.Marshal(source.Data)
		if err != nil || len(encoded) > MaxRecordSize {
			return 0, ErrTooLarge
		}
		var normalized map[string]interface{}
		if err := json.Unmarshal(encoded, &normalized); err != nil || len(normalized) == 0 {
			return 0, ErrNoData
		}
		if seen[source.ID] {
			return 0, fmt.Errorf("duplicate archived record %q", source.ID)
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
				return 0, fmt.Errorf("archived record %q conflicts with destination", restored.ID)
			}
			identical = true
			break
		}
		if identical {
			continue
		}
		if owned+len(added) >= MaxRecords {
			return 0, ErrFull
		}
		next = append(next, restored)
		added = append(added, restored)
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
