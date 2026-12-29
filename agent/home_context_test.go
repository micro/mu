package agent

import (
	"mu/inbox"
	"mu/internal/group"
	"mu/internal/thread"
	"strings"
	"testing"
	"time"
)

func TestPersonalInboxScope(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "personal-inbox-test"
	for _, row := range []struct{ owner, client, text string }{
		{owner, "mail", "unread mail"},
		{owner, "sms", "unread text"},
		{owner, "mail", "already seen"},
		{owner, thread.WebClient, "local chat"},
		{owner, "cli", "local terminal"},
		{"other-inbox-owner", "mail", "another account"},
	} {
		th := thread.Open(row.owner, row.client, row.text)
		thread.Add(thread.Message{Account: row.owner, Thread: th.ID, Role: thread.RoleAgent, Text: row.text})
		if row.text == "already seen" {
			thread.MarkSeen(owner, th.ID)
		}
	}
	for i := 0; i < 2; i++ {
		result, err := inbox.UnreadSummary(owner)
		if err != nil || !strings.Contains(string(result), `"unread":4`) || !strings.Contains(string(result), "unread mail") || !strings.Contains(string(result), "unread text") || !strings.Contains(string(result), "local chat") || !strings.Contains(string(result), "local terminal") {
			t.Fatal(result, err)
		}
		for _, secret := range []string{"already seen", "another account"} {
			if strings.Contains(string(result), secret) {
				t.Fatal(result)
			}
		}
	}
}

func TestMarkInboxRead(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "inbox-read-test"
	add := func(account, channel string) string {
		th := thread.Open(account, channel, channel)
		thread.Add(thread.Message{Account: account, Thread: th.ID, Role: thread.RoleAgent, Text: "test"})
		return th.ID
	}
	sms := add(owner, "sms")
	add(owner, "mail")
	other := add("another-read-test", "mail")
	local := add(owner, thread.WebClient)
	for _, id := range []string{"", other} {
		if _, err := inbox.MarkInboxRead(owner, id, false); err == nil {
			t.Fatal("accepted invalid selection", id)
		}
	}
	if _, err := inbox.MarkInboxRead(owner, sms, true); err == nil {
		t.Fatal("ambiguous selection")
	}
	if got, err := inbox.MarkInboxRead(owner, local, false); err != nil || string(got) != `{"unread":2}` {
		t.Fatal(got, err)
	}
	if got, err := inbox.MarkInboxRead(owner, sms, false); err != nil || string(got) != `{"unread":1}` || inbox.UnreadRows(owner)[0].Client != "mail" {
		t.Fatal(got, err)
	}
	if got, err := inbox.MarkInboxRead(owner, "", true); err != nil || string(got) != `{"unread":0}` || len(inbox.UnreadRows("another-read-test")) != 1 {
		t.Fatal(got, err)
	}
}

func TestSharedInboxRead(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "shared-inbox-read"
	g, err := group.Create(owner, "Shared plans", false)
	if err != nil {
		t.Fatal(err)
	}
	c, err := group.SaveConversation(g.ID, owner, "", "Weekend", "")
	if err != nil {
		t.Fatal(err)
	}
	group.NoteMessage(g.ID, c.ID, time.Now().UTC())
	if got, err := inbox.UnreadSummary(owner); err != nil || !strings.Contains(string(got), "Weekend") {
		t.Fatal(got, err)
	}
	if _, err := inbox.MarkInboxRead("outsider", c.ID, false); err == nil {
		t.Fatal("nonmember")
	}
	if got, err := inbox.MarkInboxRead(owner, c.ID, false); err != nil || string(got) != `{"unread":0}` {
		t.Fatal(got, err)
	}
}
