package agent

import (
	"errors"
	"testing"
	"time"

	"mu/internal/thread"
)

func TestAskCannotContinueImportedConversation(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	now := time.Now().UTC().Truncate(time.Second)
	plan, err := thread.PreparePrivateRestore("owner", []thread.ExportThread{{
		Thread:   thread.Thread{ID: "imported-chat", Account: "source", Client: thread.WebClient, Key: "source-run", Started: now, Updated: now},
		Messages: []thread.Message{{ID: "imported-turn", Thread: "imported-chat", Account: "source", Role: thread.RolePerson, Text: "Old question", At: now}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := thread.RestorePrivate(plan); err != nil {
		t.Fatal(err)
	}

	if _, err := Ask(AskRequest{Account: "owner", On: "imported-chat", Client: thread.WebClient, Text: "Continue"}); !errors.Is(err, errNoConversation) {
		t.Fatalf("Ask imported conversation error = %v", err)
	}
	if got := thread.Messages("owner", "imported-chat", 0); len(got) != 1 {
		t.Fatalf("imported conversation mutated: %#v", got)
	}
}
