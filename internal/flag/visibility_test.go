package flag

import (
	"encoding/json"
	"fmt"
	"testing"

	"mu/internal/event"
	"mu/internal/persist"
)

func TestVisibilityEventsShareTheDurableFlagBoundary(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	mutex.Lock()
	flags = make(map[string]*FlaggedItem)
	mutex.Unlock()

	// Community reports remain facts of their own. The threshold transition
	// adds one explicit visibility event in the same durable flags commit.
	for i := 1; i <= 3; i++ {
		if _, _, err := Add("comment", "reported-comment", fmt.Sprintf("reporter-%d", i)); err != nil {
			t.Fatal(err)
		}
	}
	want := []event.Record{
		{Type: event.ContentReported, Service: "comment", Resource: "reported-comment"},
		{Type: event.ContentReported, Service: "comment", Resource: "reported-comment"},
		{Type: event.ContentReported, Service: "comment", Resource: "reported-comment"},
		{Type: event.ContentHidden, Service: "comment", Resource: "reported-comment", Correlation: "1"},
	}
	for _, kind := range []string{"post", "comment", "social", "app"} {
		id := "operator-" + kind
		if err := AdminFlag(kind, id, "operator"); err != nil {
			t.Fatal(err)
		}
		want = append(want, event.Record{Type: event.ContentHidden, Service: kind, Resource: id, Correlation: "1"})
		if err := ApproveRevision(kind, id, "r1"); err != nil {
			t.Fatal(err)
		}
		want = append(want, event.Record{Type: event.ContentRestored, Service: kind, Resource: id, Version: "r1", Correlation: "2"})
	}

	var head int
	b, err := persist.Read("outbox/head.json")
	if err != nil || json.Unmarshal(b, &head) != nil || head != len(want) {
		t.Fatalf("outbox head %q: %v", b, err)
	}
	for i, expected := range want {
		b, err = persist.Read(fmt.Sprintf("outbox/log/%020d.json", i+1))
		if err != nil {
			t.Fatal(err)
		}
		var got event.Record
		if err := json.Unmarshal(b, &got); err != nil {
			t.Fatal(err)
		}
		if got.Type != expected.Type || got.Service != expected.Service || got.Resource != expected.Resource || got.Version != expected.Version || got.Correlation != expected.Correlation {
			t.Fatalf("event %d: got %+v want %+v", i+1, got, expected)
		}
	}
	if b, err := persist.Read("flags.json"); err != nil || len(b) == 0 {
		t.Fatalf("flag state was not committed with visibility facts: %v", err)
	}
}

func TestRepeatedHideReturnsCommittedTransition(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	mutex.Lock()
	flags = make(map[string]*FlaggedItem)
	mutex.Unlock()
	first, err := ModbotFlagTransition("post", "retry-post", "r1", "HARMFUL")
	if err != nil || first != "1" {
		t.Fatalf("first hide transition: %q %v", first, err)
	}
	second, err := ModbotFlagTransition("post", "retry-post", "r1", "HARMFUL")
	if err != nil || second != first {
		t.Fatalf("retry lost committed transition: first=%q second=%q err=%v", first, second, err)
	}
}
