package notes

import (
	"fmt"
	"regexp"
	"strings"

	"mu/internal/data"
)

var restoreID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

// Restore merges private notes into the authenticated destination owner.
// It never overwrites or evicts an existing note: a conflict rejects the
// entire batch. Identical notes are skipped, making retry safe. The import
// coordinator must remap every SourceThread before calling this store; this
// package cannot verify a conversation or grant access to it.
func Restore(owner string, imported []Entry) (int, error) {
	if owner == "" {
		return 0, fmt.Errorf("destination account required")
	}
	if len(imported) > MaxPerUser {
		return 0, fmt.Errorf("note archive exceeds account limit")
	}
	mu.Lock()
	defer mu.Unlock()

	current := store[owner]
	next := append([]*Entry(nil), current...)
	added := make([]*Entry, 0, len(imported))
	var seen []Entry
	for _, note := range imported {
		if !restoreID.MatchString(note.ID) || strings.TrimSpace(note.Title) == "" || note.Title != strings.TrimSpace(note.Title) || strings.TrimSpace(note.Text) == "" {
			return 0, fmt.Errorf("invalid exported note")
		}
		for _, prior := range seen {
			if prior.ID == note.ID || strings.EqualFold(prior.Title, note.Title) {
				return 0, fmt.Errorf("duplicate note in archive")
			}
		}
		seen = append(seen, note)

		identical := false
		for _, old := range current {
			if old.ID != note.ID && !strings.EqualFold(old.Title, note.Title) {
				continue
			}
			if old.ID != note.ID || old.Title != note.Title || old.Text != note.Text ||
				old.SourceThread != note.SourceThread || !old.CreatedAt.Equal(note.CreatedAt) || !old.UpdatedAt.Equal(note.UpdatedAt) {
				return 0, fmt.Errorf("note conflicts with an existing destination note")
			}
			identical = true
		}
		if identical {
			continue
		}
		copy := note
		next = append(next, &copy)
		added = append(added, &copy)
	}
	if len(next) > MaxPerUser {
		return 0, fmt.Errorf("import would exceed the destination note limit")
	}
	if len(added) == 0 {
		return 0, nil
	}
	// Persist the replacement owner slice before publishing it in memory.
	// Preserve all other accounts' existing note slices unchanged.
	updated := make(map[string][]*Entry, len(store)+1)
	for id, notes := range store {
		updated[id] = notes
	}
	updated[owner] = next
	if err := data.SaveJSON("memory.json", updated); err != nil {
		return 0, err
	}
	store = updated
	for _, note := range added {
		index(owner, note)
	}
	return len(added), nil
}
