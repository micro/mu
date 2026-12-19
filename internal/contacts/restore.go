package contacts

import (
	"encoding/json"
	"fmt"
	"strings"

	"mu/internal/userdb"
)

// PreparePrivateRestore validates an exported address book and remaps record
// IDs that still belong to another account on this server. Archive ownership
// and visibility are never carried into the destination account.
func PreparePrivateRestore(destination string, exported userdb.ExportCollection) ([]userdb.Record, error) {
	if exported.Namespace != ns || exported.Collection != collection || len(exported.Records) > userdb.MaxRecords {
		return nil, fmt.Errorf("contact collection does not match its archive path")
	}
	records := make([]userdb.Record, len(exported.Records))
	for i, source := range exported.Records {
		encoded, err := json.Marshal(source.Data)
		if err != nil || len(encoded) > userdb.MaxRecordSize {
			return nil, fmt.Errorf("contact %q is invalid", source.ID)
		}
		var fields map[string]interface{}
		if err := json.Unmarshal(encoded, &fields); err != nil {
			return nil, fmt.Errorf("contact %q is invalid", source.ID)
		}
		for key, value := range fields {
			switch key {
			case "name", "email", "phone", "note":
				if _, ok := value.(string); !ok {
					return nil, fmt.Errorf("contact %q has an invalid %s", source.ID, key)
				}
			default:
				return nil, fmt.Errorf("contact %q has an unknown field", source.ID)
			}
		}
		name, _ := fields["name"].(string)
		if strings.TrimSpace(name) == "" {
			return nil, fmt.Errorf("contact %q has no name", source.ID)
		}
		if email, _ := fields["email"].(string); email != "" && !strings.Contains(strings.TrimSpace(email), "@") {
			return nil, fmt.Errorf("contact %q has an invalid email address", source.ID)
		}
		records[i] = source
		records[i].Data = fields
	}
	return userdb.RemapPrivateRecordIDs(ns, destination, collection, records)
}

// ValidatePrivateRestore checks an address-book restore without changing it.
func ValidatePrivateRestore(destination string, records []userdb.Record) error {
	return userdb.ValidateRestorePrivate(ns, destination, collection, records)
}

// RestorePrivate restores contacts for destination and refreshes the private
// search index only after the canonical records have committed.
func RestorePrivate(destination string, records []userdb.Record) (int, error) {
	added, err := userdb.RestorePrivate(ns, destination, collection, records)
	if err != nil || added == 0 {
		return added, err
	}
	for _, contact := range List(destination) {
		index(contact)
	}
	return added, nil
}
