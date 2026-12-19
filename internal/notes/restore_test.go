package notes

import (
	"testing"
	"time"
)

func TestRestorePrivateNotesConflictAndRetry(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	source, target, other := "restore-note-source", "restore-note-target", "restore-note-other"
	defer Clear(source)
	defer Clear(target)
	defer Clear(other)
	Add(source, "First", "source content")
	Add(other, "First", "other content")
	note := *All(source)[0]
	if n, err := Restore(target, []Entry{note}); err != nil || n != 1 {
		t.Fatalf("initial restore: %d %v", n, err)
	}
	if got := All(target); len(got) != 1 || got[0].ID != note.ID || got[0].Text != note.Text || !got[0].CreatedAt.Equal(note.CreatedAt) {
		t.Fatalf("restored note: %+v", got)
	}
	if n, err := Restore(target, []Entry{note}); err != nil || n != 0 {
		t.Fatalf("retry: %d %v", n, err)
	}
	conflict := note
	conflict.Title = "FIRST"
	conflict.Text = "overwritten"
	addition := Entry{ID: "new-id", Title: "Second", Text: "new", CreatedAt: time.Now(), UpdatedAt: time.Now()}
	if _, err := Restore(target, []Entry{addition, conflict}); err == nil {
		t.Fatal("conflict accepted")
	}
	if Get(target, "Second") != "" || Get(target, "First") != note.Text || Get(other, "First") != "other content" || Get(source, "First") != "source content" {
		t.Fatal("conflict changed data")
	}
	if _, err := Restore(target, []Entry{addition, addition}); err == nil {
		t.Fatal("duplicate archive note accepted")
	}
}

func TestValidateRestoreDoesNotMutateNotes(t *testing.T) {
	const owner = "validate-notes-owner"
	Clear(owner)
	defer Clear(owner)
	note := Entry{ID: "portable-note", Title: "Portable", Text: "Keep this", CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}
	if err := ValidateRestore(owner, []Entry{note}); err != nil {
		t.Fatal(err)
	}
	if got := Get(owner, note.Title); got != "" {
		t.Fatalf("validation mutated notes: %q", got)
	}
	Add(owner, note.Title, "Different")
	if err := ValidateRestore(owner, []Entry{note}); err == nil {
		t.Fatal("conflict passed validation")
	}
}
