package agent

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"mu/internal/userdb"
)

// PreparePrivateAgentRestore turns archived roster records into dormant,
// destination-owned definitions. The portable part is the thing a person
// wrote: name, description, instruction and service choices. Everything that
// conveys authority or public reach is omitted: credentials, payment policy,
// app publishing, profile links, mail tags and previous addresses.
//
// Service choices are retained only when this instance currently provides
// them. Even then the agent cannot run until its owner reviews and saves the
// scope; an archive is data, not permission to act in another account.
func PreparePrivateAgentRestore(destination string, exported userdb.ExportCollection) ([]userdb.Record, error) {
	if exported.Namespace != ns || exported.Collection != collection || len(exported.Records) > userdb.MaxRecords {
		return nil, errors.New("agent collection does not match the archive path")
	}
	records, err := userdb.RemapPrivateRecordIDs(ns, destination, collection, exported.Records)
	if err != nil {
		return nil, err
	}
	for i := range records {
		stringField := func(name string) (string, error) {
			value, present := records[i].Data[name]
			if !present || value == nil {
				return "", nil
			}
			text, ok := value.(string)
			if !ok {
				return "", fmt.Errorf("agent %q has an invalid %s", records[i].ID, name)
			}
			return strings.TrimSpace(text), nil
		}
		name, err := stringField("name")
		if err != nil {
			return nil, err
		}
		prompt, err := stringField("prompt")
		if err != nil {
			return nil, err
		}
		description, err := stringField("description")
		if err != nil {
			return nil, err
		}
		rawServices, err := stringField("services")
		if err != nil {
			return nil, err
		}
		// Existing roster records predate the current form and API limits. Keep
		// any non-empty definition that already fits userdb's record bound rather
		// than letting one older prompt block recovery of the whole archive. It is
		// dormant and can be shortened in the review editor before activation.
		if name == "" || prompt == "" {
			return nil, fmt.Errorf("agent %q is outside the supported limits", records[i].ID)
		}
		services := validServices(strings.Split(rawServices, ","))
		records[i].Data = map[string]interface{}{
			"name":           name,
			"kind":           Hosted,
			"prompt":         prompt,
			"description":    description,
			"model":          "",
			"services":       strings.Join(services, ","),
			"tag":            "",
			"former":         "",
			"created":        records[i].Created.Format(time.RFC3339),
			"pending_review": true,
		}
	}
	return records, nil
}

func agentRestoreLimit(destination string) int {
	if limit := agentAllowance(destination); limit > 0 && limit < userdb.MaxRecords {
		return limit
	}
	return userdb.MaxRecords
}

// ValidatePrivateAgentRestore applies the account's agent capacity before any
// store in the wider account import is changed.
func ValidatePrivateAgentRestore(destination string, records []userdb.Record) error {
	return userdb.ValidateRestorePrivateLimit(ns, destination, collection, records, agentRestoreLimit(destination))
}

// RestorePrivateAgents repeats the capacity check atomically with the roster
// merge. It never creates a token or wallet. Name reservations are allocated
// after the durable records exist, the same order used by ordinary creation.
func RestorePrivateAgents(destination string, records []userdb.Record) (int, error) {
	rosterMutation.Lock()
	defer rosterMutation.Unlock()
	if _, err := names(); err != nil {
		return 0, err
	}
	added, err := userdb.RestorePrivateLimit(ns, destination, collection, records, agentRestoreLimit(destination))
	if err != nil {
		return 0, err
	}
	for _, record := range records {
		a := For(destination, record.ID)
		if a == nil || !a.PendingReview {
			continue
		}
		if err := reserveName(a); err != nil {
			return added, err
		}
	}
	return added, nil
}
