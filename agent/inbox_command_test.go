package agent

import (
	"context"
	"strings"
	"testing"
	"time"

	gmai "go-micro.dev/v6/model"
	"mu/inbox"
	"mu/internal/api"
	"mu/internal/auth"
	"mu/internal/thread"
)

func TestUnreadWriteThenVerify(t *testing.T) {
	old := api.Operations
	api.Operations = inbox.PublicOperations()
	defer func() { api.Operations = old }()
	const owner = "unread_verify"
	auth.SetAccountForTest(&auth.Account{ID: owner, Admin: true, Approved: true})
	defer auth.RemoveAccountForTest(owner)
	th := thread.Open(owner, thread.WhatsAppClient, "fixture")
	Answered(owner, th.ID, "Done.", "")
	calls := 0
	run := dedupeNativeToolCalls()(func(ctx context.Context, c gmai.ToolCall) gmai.ToolResult {
		calls++
		text, err := api.CallPersonal(owner, c.Name, c.Input)
		if err != nil {
			t.Fatal(err)
		}
		return gmai.ToolResult{ID: c.ID, Content: text}
	})
	ctx := context.Background()
	before := run(ctx, gmai.ToolCall{ID: "1", Name: "inbox_unread"})
	write := run(ctx, gmai.ToolCall{ID: "2", Name: "inbox_mark_read", Input: map[string]any{"id": th.ID}})
	after := run(ctx, gmai.ToolCall{ID: "3", Name: "inbox_unread"})
	if calls != 3 || !strings.Contains(before.Content, th.ID) || !strings.Contains(write.Content, `"unread":false`) || !strings.Contains(write.Content, `"remaining":0`) || !strings.Contains(after.Content, `"unread":0`) || after.ID != "3" {
		t.Fatal(before, write, after)
	}
}

func TestHomeReviewFollowUp(t *testing.T) {
	const owner = "review_action"
	auth.SetAccountForTest(&auth.Account{ID: owner, Admin: true, Approved: true})
	defer auth.RemoveAccountForTest(owner)
	th := thread.Open(owner, thread.WhatsAppClient, "private-number")
	Said(owner, th.ID, "Latest brief", "", "")
	Answered(owner, th.ID, "World brief.", "")
	ask := func(text string) string {
		r, err := Ask(AskRequest{Account: owner, Client: thread.WebClient, Thread: "fixture", Text: text})
		if err != nil {
			t.Fatal(err)
		}
		return r.Text
	}
	summary := ask("Summarise my unread inbox conversations. Which need a reply?")
	if len(summary) > 125 || !strings.Contains(summary, "WhatsApp") || !strings.Contains(summary, "No reply needed") || !thread.Unread(*thread.Get(owner, th.ID)) {
		t.Fatal(summary)
	}
	other := thread.Open(owner, "mail", "later")
	Answered(owner, other.ID, "Later arrival", "")
	if got := ask("Mark as read"); got != "Marked as read." || thread.Unread(*thread.Get(owner, th.ID)) || !thread.Unread(*thread.Get(owner, other.ID)) {
		t.Fatal(got)
	}
}

func TestReviewedSnapshotRetainsNewArrival(t *testing.T) {
	const owner = "snapshot_verify"
	th := thread.Open(owner, "mail", "fixture")
	Answered(owner, th.ID, "one", "")
	through := thread.Get(owner, th.ID).Updated
	thread.Add(thread.Message{Account: owner, Thread: th.ID, Role: thread.RolePerson, From: "sender", Text: "two", At: through.Add(time.Second)})
	state, err := inbox.MarkReviewed(owner, th.ID, through)
	if err != nil || !state.Unread || state.Remaining != 1 {
		t.Fatal(state, err)
	}
}

func TestReviewToolScope(t *testing.T) {
	old := api.Operations
	api.Operations = inbox.PublicOperations()
	defer func() { api.Operations = old }()
	opts := QueryOpts{interactive: true, inboxReview: true}
	if got := len(managementTools("review_scope", opts)); got != 2 {
		t.Fatal(got)
	}
}
