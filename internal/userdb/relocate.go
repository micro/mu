package userdb

import (
	"encoding/json"
	"fmt"
	"reflect"

	"mu/internal/event"
)

// RelocateCollections moves the selected collections into a replacement
// namespace without changing record IDs, owners, visibility or timestamps.
// It is for trusted runtime migrations only; never expose it as an SDK call.
// An already-empty source is a no-op. All collections move in one recoverable
// transaction, so replies cannot lose their parent records on interruption.
func RelocateCollections(source, destination string, collections ...string) error {
	if source == destination {
		return nil
	}
	mu.Lock()
	defer mu.Unlock()
	writes := map[string][]byte{}
	for _, collection := range collections {
		from, err := key(source, collection)
		if err != nil {
			return err
		}
		to, err := key(destination, collection)
		if err != nil {
			return err
		}
		old, err := loadChecked(from)
		if err != nil {
			return err
		}
		if len(old) == 0 {
			continue
		}
		current, err := loadChecked(to)
		if err != nil {
			return err
		}
		seen := make(map[string]Record, len(current))
		for _, r := range current {
			seen[r.ID] = r
		}
		for _, r := range old {
			if prior, exists := seen[r.ID]; exists {
				if !reflect.DeepEqual(prior, r) {
					return fmt.Errorf("conflicting record in %s", collection)
				}
				continue
			}
			current = append(current, r)
			seen[r.ID] = r
		}
		encoded, err := json.Marshal(current)
		if err != nil {
			return err
		}
		writes[to] = encoded
		writes[from] = []byte("[]")
	}
	if len(writes) == 0 {
		return nil
	}
	return event.Commit(writes)
}
