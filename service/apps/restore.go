package apps

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"sort"
	"sync"

	"mu/internal/data"
)

var storeMu sync.Mutex

// ArchivedStore is the private legacy mu.store state for one app. The owner
// is deliberately absent: restore always binds the data to the authenticated
// destination account.
type ArchivedStore struct {
	Slug string
	Data map[string]interface{}
}

// ValidateStoreRestore checks all app stores without changing the destination.
// RestoreStores repeats the check while holding the same lock as ordinary app
// SDK store writes.
func ValidateStoreRestore(owner string, stores []ArchivedStore) error {
	storeMu.Lock()
	defer storeMu.Unlock()
	_, err := planStoreRestore(owner, stores)
	return err
}

// RestoreStores imports private legacy app state without overwriting an
// existing destination store. Identical retries are skipped. A return count is
// the number of app stores created, not the number of individual keys.
func RestoreStores(owner string, stores []ArchivedStore) (int, error) {
	storeMu.Lock()
	defer storeMu.Unlock()
	planned, err := planStoreRestore(owner, stores)
	if err != nil {
		return 0, err
	}
	slugs := make([]string, 0, len(planned))
	for slug := range planned {
		slugs = append(slugs, slug)
	}
	sort.Strings(slugs)
	for _, slug := range slugs {
		if err := data.SaveJSON(storeKey(slug, owner), planned[slug]); err != nil {
			return 0, err
		}
	}
	return len(planned), nil
}

func planStoreRestore(owner string, stores []ArchivedStore) (map[string]map[string]interface{}, error) {
	if owner == "" {
		return nil, fmt.Errorf("destination account required")
	}
	planned := make(map[string]map[string]interface{}, len(stores))
	seen := make(map[string]bool, len(stores))
	for _, archived := range stores {
		if !slugRe.MatchString(archived.Slug) || seen[archived.Slug] {
			return nil, fmt.Errorf("invalid or duplicate archived app store")
		}
		seen[archived.Slug] = true
		normalized, err := validateArchivedStore(archived.Data)
		if err != nil {
			return nil, fmt.Errorf("app %s: %w", archived.Slug, err)
		}
		current, exists, err := readStore(storeKey(archived.Slug, owner))
		if err != nil {
			return nil, err
		}
		if exists {
			if !reflect.DeepEqual(current, normalized) {
				return nil, fmt.Errorf("app %s data conflicts with destination", archived.Slug)
			}
			continue
		}
		if len(normalized) > 0 {
			planned[archived.Slug] = normalized
		}
	}
	return planned, nil
}

func validateArchivedStore(store map[string]interface{}) (map[string]interface{}, error) {
	if store == nil || len(store) > MaxStoreKeys {
		return nil, fmt.Errorf("store exceeds the app key limit")
	}
	for key, value := range store {
		if key == "" {
			return nil, fmt.Errorf("store contains an empty key")
		}
		encoded, err := json.Marshal(value)
		if err != nil || len(encoded) > MaxStoreValueSize {
			return nil, fmt.Errorf("store value exceeds the app value limit")
		}
	}
	encoded, err := json.Marshal(store)
	if err != nil {
		return nil, fmt.Errorf("store is not valid JSON")
	}
	var normalized map[string]interface{}
	if err := json.Unmarshal(encoded, &normalized); err != nil {
		return nil, fmt.Errorf("store is not valid JSON")
	}
	return normalized, nil
}

func readStore(key string) (map[string]interface{}, bool, error) {
	content, err := data.LoadFile(key)
	if os.IsNotExist(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	var store map[string]interface{}
	if err := json.Unmarshal(content, &store); err != nil {
		return nil, false, fmt.Errorf("existing app data is invalid: %w", err)
	}
	if store == nil {
		store = map[string]interface{}{}
	}
	return store, true, nil
}

func storeKey(slug, owner string) string { return "apps/" + slug + "/" + owner + ".json" }
