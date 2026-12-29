package agent

import (
	"mu/internal/thread"
	"strings"
	"testing"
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
		result, err := unreadSummary(owner)
		if err != nil || !strings.Contains(result, `"unread":2`) || !strings.Contains(result, "unread mail") || !strings.Contains(result, "unread text") {
			t.Fatal(result, err)
		}
		for _, secret := range []string{"already seen", "local chat", "local terminal", "another account"} {
			if strings.Contains(result, secret) {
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
	for _, id := range []string{"", other, local} {
		if _, err := markInboxRead(owner, id, false); err == nil {
			t.Fatal("accepted invalid selection", id)
		}
	}
	if _, err := markInboxRead(owner, sms, true); err == nil {
		t.Fatal("ambiguous selection")
	}
	if got, err := markInboxRead(owner, sms, false); err != nil || got != `{"unread":1}` || thread.UnreadInbox(owner)[0].Client != "mail" {
		t.Fatal(got, err)
	}
	if got, err := markInboxRead(owner, "", true); err != nil || got != `{"unread":0}` || len(thread.UnreadInbox("another-read-test")) != 1 {
		t.Fatal(got, err)
	}
}
