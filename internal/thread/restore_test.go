package thread

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"mu/internal/result"
)

func TestPrivateConversationRestorePreservesHistoryWithoutLiveAuthority(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	now := time.Now().UTC().Truncate(time.Second)
	exported := []ExportThread{{
		Thread:   Thread{ID: "conversation-one", Account: "source", Client: "mail", Key: "<chain@example.test>", Subject: "Plans", Agent: "source-agent", Attachment: "brief:private", Parties: []Party{{Kind: RolePerson, Key: "friend@example.test", Name: "Friend", Joined: now}, {Kind: RoleAgent, Name: "Helper", Agent: "source-agent", Joined: now}}, Started: now, Updated: now, Held: true},
		Messages: []Message{{ID: "message-one", Thread: "conversation-one", Account: "source", Role: RolePerson, Text: "Are we still meeting?", At: now, Ref: "<message@example.test>", From: "friend@example.test", To: "owner@example.test", Workflow: "run-private", Source: &Source{Service: "mail", ID: "private-source"}, SourceHTML: "<p>unsafe copy</p>", Results: []result.Item{{Kind: "note", ID: "private-note", URL: "/notes/private", Title: "Plan", Body: "Remember the plan"}}}},
	}}
	plan, err := PreparePrivateRestore("destination", exported)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidatePrivateRestore(plan); err != nil {
		t.Fatal(err)
	}
	if added, err := RestorePrivate(plan); err != nil || added != 1 {
		t.Fatalf("restore = %d, %v", added, err)
	}
	got := Get("destination", "conversation-one")
	if got == nil || got.Account != "destination" || !got.Imported || got.Held || got.Agent != "" || got.Attachment != "" || len(got.Parties) != 2 || got.Parties[0].Name != "Friend" || got.Parties[1].Agent != "" {
		t.Fatalf("thread = %#v", got)
	}
	if Get("source", "conversation-one") != nil || Get("another", "conversation-one") != nil {
		t.Fatal("restored conversation escaped destination ownership")
	}
	messages := Messages("destination", got.ID, 0)
	if len(messages) != 1 || messages[0].Ref != "<message@example.test>" || messages[0].From != "friend@example.test" || messages[0].To != "owner@example.test" || messages[0].Workflow != "" || messages[0].Source != nil || messages[0].SourceHTML != "" {
		t.Fatalf("messages = %#v", messages)
	}
	if len(messages[0].Results) != 1 || messages[0].Results[0].Title != "Plan" || messages[0].Results[0].ID != "" || messages[0].Results[0].URL != "" {
		t.Fatalf("safe result = %#v", messages[0].Results)
	}
	if found := Find("destination", got.Client, got.Key); found != nil {
		t.Fatalf("imported provider identity resolved as live thread: %#v", found)
	}
	if found := ByRef("destination", "<message@example.test>"); found != nil {
		t.Fatalf("imported message reference resolved as live thread: %#v", found)
	}
	if found := OpenAt("destination", got.Client, got.Key, now.Add(time.Hour)); found == nil || found.ID == got.ID {
		t.Fatalf("live provider traffic reused imported thread: %#v", found)
	}
	if added := Add(Message{Account: "destination", Thread: got.ID, Role: RolePerson, Text: "New live turn", At: now.Add(time.Hour)}); added != "" {
		t.Fatalf("imported history accepted a live message: %q", added)
	}
	if added, err := RestorePrivate(plan); err != nil || added != 0 {
		t.Fatalf("retry = %d, %v", added, err)
	}
}

func TestPreparePrivateRestoreRejectsMappedIDCollisions(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	ensure()
	now := time.Now().UTC().Truncate(time.Second)
	sourceID := "source"
	mappedID := stableRestoreID("thread", "destination", sourceID)

	// Force sourceID to remap, then include its deterministic destination ID
	// as a second source record. The archive must not collapse the two.
	foreign := &Thread{ID: sourceID, Account: "other", Client: "mail", Key: "foreign", Started: now, Updated: now}
	mu.Lock()
	threads[sourceID] = foreign
	ownUnlocked(foreign)
	mu.Unlock()

	archive := []ExportThread{
		{Thread: Thread{ID: sourceID, Account: "source", Client: "mail", Key: "one", Started: now, Updated: now}},
		{Thread: Thread{ID: mappedID, Account: "source", Client: "mail", Key: "two", Started: now, Updated: now}},
	}
	if _, err := PreparePrivateRestore("destination", archive); err == nil || !strings.Contains(err.Error(), "same destination ID") {
		t.Fatalf("PreparePrivateRestore collision error = %v", err)
	}
}

func TestPrivateRestoreRechecksMessageIDsAtCommit(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	now := time.Now().UTC().Truncate(time.Second)
	archive := []ExportThread{{
		Thread:   Thread{ID: "imported-thread", Account: "source", Client: "mail", Key: "chain", Started: now, Updated: now},
		Messages: []Message{{ID: "imported-message", Thread: "imported-thread", Account: "source", Role: RolePerson, Text: "History", At: now}},
	}}
	plan, err := PreparePrivateRestore("destination", archive)
	if err != nil {
		t.Fatal(err)
	}

	// A live write can occur after preflight. Restore must recheck under the
	// commit lock instead of introducing a duplicate destination message ID.
	live := OpenAt("destination", WebClient, "live", now)
	if got := Add(Message{ID: "imported-message", Thread: live.ID, Account: "destination", Role: RolePerson, Text: "Live", At: now}); got == "" {
		t.Fatal("failed to create destination collision")
	}
	if added, err := RestorePrivate(plan); err == nil || added != 0 || !strings.Contains(err.Error(), "conflicts with destination") {
		t.Fatalf("RestorePrivate collision = %d, %v", added, err)
	}
	if Get("destination", "imported-thread") != nil {
		t.Fatal("restore partially committed after message collision")
	}
}

func TestPrivateRestoreNoopIgnoresDestinationQuota(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	ensure()
	mu.Lock()
	for i := 0; i <= maxRestoreThreads; i++ {
		id := fmt.Sprintf("existing-%d", i)
		current := &Thread{ID: id, Account: "destination", Client: WebClient, Key: id}
		threads[id] = current
		ownUnlocked(current)
	}
	mu.Unlock()

	plan, err := PreparePrivateRestore("destination", nil)
	if err != nil {
		t.Fatalf("empty restore failed at destination quota: %v", err)
	}
	if added, err := RestorePrivate(plan); err != nil || added != 0 {
		t.Fatalf("empty restore = %d, %v", added, err)
	}
}

func TestPrivateConversationRestoreCollisionMappingSurvivesSourceDeletion(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	source := Open("source", WebClient, "source-chat")
	Add(Message{Account: "source", Thread: source.ID, Role: RolePerson, Text: "Portable history"})
	exported := Export("source")

	first, err := PreparePrivateRestore("destination", exported)
	if err != nil {
		t.Fatal(err)
	}
	if first.items[0].Thread.ID == source.ID {
		t.Fatal("same-server source ID was not remapped")
	}
	mapped := first.items[0].Thread.ID
	if added, err := RestorePrivate(first); err != nil || added != 1 {
		t.Fatalf("restore = %d, %v", added, err)
	}
	Delete("source", source.ID)
	retry, err := PreparePrivateRestore("destination", exported)
	if err != nil {
		t.Fatal(err)
	}
	if retry.items[0].Thread.ID != mapped {
		t.Fatalf("retry ID = %q, want %q", retry.items[0].Thread.ID, mapped)
	}
	if added, err := RestorePrivate(retry); err != nil || added != 0 {
		t.Fatalf("retry = %d, %v", added, err)
	}
}

func TestPrivateConversationRestoreRejectsConflictWithoutAddingBatch(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	now := time.Now().UTC().Truncate(time.Second)
	base := ExportThread{Thread: Thread{ID: "existing", Account: "source", Client: WebClient, Key: "key", Started: now, Updated: now}, Messages: []Message{{ID: "message", Thread: "existing", Account: "source", Role: RolePerson, Text: "Original", At: now}}}
	plan, err := PreparePrivateRestore("destination", []ExportThread{base})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := RestorePrivate(plan); err != nil {
		t.Fatal(err)
	}
	conflict := base
	conflict.Messages = append([]Message(nil), base.Messages...)
	conflict.Messages[0].Text = "Changed"
	addition := ExportThread{Thread: Thread{ID: "addition", Account: "source", Client: WebClient, Key: "other", Started: now, Updated: now}, Messages: []Message{{ID: "other-message", Thread: "addition", Account: "source", Role: RolePerson, Text: "Other", At: now}}}
	if _, err := PreparePrivateRestore("destination", []ExportThread{addition, conflict}); err == nil {
		t.Fatal("conflicting conversation accepted")
	}
	if Get("destination", "addition") != nil {
		t.Fatal("batch changed before conflict rejection")
	}
}
