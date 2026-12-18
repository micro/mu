package app

import (
	"strings"
	"testing"
)

func TestInboxControlsKeepMailActionsSeparateFromChats(t *testing.T) {
	got := InboxControls("/inbox", "", "", "csrf", "/mail?view=settings")
	for _, want := range []string{`href="/inbox/new"`, `href="/mail?view=settings"`, `name="q"`} {
		if !strings.Contains(got, want) {
			t.Fatalf("Inbox controls missing %s", want)
		}
	}
	if strings.Contains(got, `href="/agent?view=new-chat"`) {
		t.Fatal("Inbox controls duplicate the Chats navigation action")
	}
}
