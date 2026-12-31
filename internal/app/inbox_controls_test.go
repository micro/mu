package app

import (
	"strings"
	"testing"
)

func TestInboxControlsKeepMailActionsSeparateFromChats(t *testing.T) {
	got := InboxControls("/inbox", "", "", "csrf", "/mail?view=settings")
	if strings.Contains(got, "Mail settings") || strings.Contains(got, "Outbox") {
		t.Fatal("mail administration in general inbox")
	}
	mail := InboxControls("/inbox", "mail", "", "csrf", "/mail?view=settings")
	if !strings.Contains(mail, `href="/mail" class="link-text">Open Mail</a>`) || !strings.Contains(mail, `href="/mail?view=settings"`) || !strings.Contains(mail, "Outbox") {
		t.Fatal("missing mail actions")
	}
	for _, want := range []string{`href="/inbox/new"`, `href="/mail"`, `name="q"`} {
		if !strings.Contains(got, want) {
			t.Fatalf("Inbox controls missing %s", want)
		}

	}
	if strings.Contains(got, `href="/chats/new"`) {
		t.Fatal("Inbox controls duplicate the Chats navigation action")
	}
}

func TestInboxSearchUsesSharedAccessiblePrivateSearch(t *testing.T) {
	for _, tc := range []struct {
		filter, action, label string
	}{
		{"", "/inbox", "Search your inbox"},
		{"unread", "/inbox?filter=unread", "Search your inbox"},
		{"junk", "/inbox?view=junk", "Search junk mail"},
	} {
		got := InboxControls("/inbox", tc.filter, `a"<b`, `c"`, "/mail")
		for _, want := range []string{
			`action="` + tc.action + `" method="POST"`,
			`name="_csrf" value="c&#34;"`,
			`aria-label="` + tc.label + `"`,
			`value="a&#34;&lt;b" autocomplete="off"`,
			`class="ib-search-clear" href="` + tc.action + `"`,
		} {
			if !strings.Contains(got, want) {
				t.Errorf("filter %q: missing %s in %s", tc.filter, want, got)
			}
		}
	}
	if strings.Contains(InboxControls("/inbox", "", "", "csrf", "/mail"), `ib-search-clear`) {
		t.Fatal("empty search must not show Clear")
	}
}
