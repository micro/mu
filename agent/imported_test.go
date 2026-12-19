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
		Thread:   thread.Thread{ID: "imported-chat", Account: "source", Client: thread.WebClient, Key: "source-run", Started: now, Updated: now, Seen: now, Visited: now},
		Messages: []thread.Message{{ID: "imported-turn", Thread: "imported-chat", Account: "source", Role: thread.RolePerson, Text: "Old question", At: now}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := thread.RestorePrivate(plan); err != nil {
		t.Fatal(err)
	}
	if recent := RecentConversation("owner", ""); recent != nil {
		t.Fatalf("imported history resumed as live chat: %#v", recent)
	}
	if got := openThread("owner", "imported-chat"); got != "" {
		t.Fatalf("streaming continuation opened imported history: %q", got)
	}
	if got := chatThreads("owner", "", true); len(got) != 0 {
		t.Fatalf("imported history selected for implicit resumption: %#v", got)
	}
	if got := ClientHistory("owner", "imported-chat"); got.ID != "" || len(got.Messages) != 0 {
		t.Fatalf("JSON client resumed imported history: %#v", got)
	}

	if _, err := Ask(AskRequest{Account: "owner", On: "imported-chat", Client: thread.WebClient, Text: "Continue"}); !errors.Is(err, errNoConversation) {
		t.Fatalf("Ask imported conversation error = %v", err)
	}
	if got := thread.Messages("owner", "imported-chat", 0); len(got) != 1 {
		t.Fatalf("imported conversation mutated: %#v", got)
	}
}
