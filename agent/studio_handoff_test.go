package agent

import (
	"strings"
	"testing"

	"mu/internal/auth"
	"mu/internal/notes"
	"mu/internal/thread"
	"mu/service/chat"
	"mu/service/mail"
)

func TestStudioHandoff(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "studio_handoff_test"
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true, Admin: true})
	defer auth.RemoveAccountForTest(owner)
	replies.once.Do(func() {})
	replies.jobs = map[string]pendingReply{}
	replies.active = map[string]string{}
	defer func() { replies.jobs = map[string]pendingReply{} }()
	notes.Add(owner, "Plan", "Use silver")
	defer notes.Clear(owner)
	notes.Add("another-handoff-owner", "Secret", "do not share")
	defer notes.Clear("another-handoff-owner")
	r := AskRequest{Account: owner, On: thread.Root(owner).ID, Client: thread.WebClient, Text: "/studio Secret\nReview design", MessageRef: "test-handoff-123456"}
	if s := studioHandoff(r); !strings.Contains(s, "couldn't find") {
		t.Fatal(s)
	}
	r.Text = "/studio Plan\nReview design"
	for i := 0; i < 2; i++ {
		a, err := Ask(r)
		if err != nil || !strings.Contains(a.Text, "[Studio]") {
			t.Fatal(a.Text, err)
		}
	}
	if len(replies.jobs) != 1 {
		t.Fatal(len(replies.jobs))
	}
	var child string
	for _, j := range replies.jobs {
		child = j.Thread
		if j.Agent != "studio" || j.Account != owner || j.Thread == r.On || j.Text != "Review design" || len(j.Context.Messages) != 1 || j.Context.Messages[0].Text != "Use silver" {
			t.Fatal("incorrect delegation")
		}
	}
	back, err := Ask(AskRequest{Account: owner, On: child, Agent: "studio", Client: thread.WebClient, Text: "/micro Plan\nReview the decision", MessageRef: "reply-back-123456"})
	if err != nil || !strings.Contains(back.Text, "[Micro]") || len(replies.jobs) != 2 {
		t.Fatal(back.Text, err)
	}

}

func TestHandoffSources(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "source-handoff"
	id, err := chat.KeepSaved(owner, chat.Said{Conv: "test", From: "someone", To: owner, Text: "review draft"})
	if err != nil {
		t.Fatal(err)
	}
	if err := mail.SendMessage("test", "test", owner, owner, "Design", "silver", "", "test-local-reference"); err != nil {
		t.Fatal(err)
	}
	msgs := mail.ListMessages(owner, 1)
	if len(msgs) == 0 {
		t.Fatal("missing local message")
	}
	for ref, want := range map[string]string{"chat:" + id: "review draft", "mail:" + msgs[0].ID: "silver"} {
		if !strings.Contains(handoffSource(owner, ref).Text, want) || handoffSource("stranger", ref).Text != "" {
			t.Fatal("wrong scope for", ref)
		}
	}
}
