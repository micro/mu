package inbox

import (
	"mu/internal/auth"
	"mu/internal/event"
	"mu/internal/service"
	"mu/internal/thread"
	"mu/service/chat"
	"mu/service/mail"
	"strings"
	"testing"
	"time"
)

func TestProjectionReplaysWithoutDuplicatesOrReadStateReset(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	at := time.Now().Add(-time.Hour)
	e := event.Record{Service: "mail", Type: "mail.received", Account: "owner", Resource: "source", Version: "1"}
	m := &service.SourceMessage{ID: "source", Ref: "message-id", Conversation: "conversation", Text: "stored body", HTML: "<p>stored body</p>", Subject: "Re: subject", From: "sender@example.com", At: at}
	if err := cacheArrival(e, m, true); err != nil {
		t.Fatal(err)
	}

	th := thread.ByRef("owner", "message-id")
	if th == nil {
		t.Fatal("missing thread")
	}
	thread.MarkSeen("owner", th.ID)
	m.Text = "updated body"
	e.Version = "2"
	if err := cacheArrival(e, m, true); err != nil {
		t.Fatal(err)
	}
	got := thread.Messages("owner", th.ID, 0)
	if len(got) != 1 || got[0].Text != "updated body" || got[0].Source.Version != "2" {
		t.Fatalf("%+v", got)
	}
	if thread.UnreadCount("owner") != 0 {
		t.Fatal("replay reset read state")
	}
	// Deletion requires no service call, including when that service is offline.
	e.Type = "mail.deleted"
	if err := indexArrival(e); err != nil {
		t.Fatal(err)
	}
	if thread.Messages("owner", th.ID, 0)[0].SourceHTML != "" {
		t.Fatal("deleted HTML retained")
	}
}
func TestMailProjectionPreservesDisplayNames(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("MAIL_DOMAIN", "micro.test")
	const owner = "mail_names_owner"
	auth.SetAccountForTest(&auth.Account{ID: owner, Name: "Asim & Co"})
	defer auth.RemoveAccountForTest(owner)
	e := event.Record{Service: "mail", Account: owner, Resource: "named-source"}
	m := &service.SourceMessage{Ref: "named-ref", Conversation: "named-conversation", Text: "Good morning", From: "agent@micro.test", To: owner + "+brief@micro.test", Facts: map[string]interface{}{"from_name": "Micro"}}
	if err := cacheArrival(e, m, true); err != nil {
		t.Fatal(err)
	}
	th := thread.ByRef(owner, m.Ref)
	got := messageBlock(owner, th, thread.Messages(owner, th.ID, 0)[0], "")
	for _, want := range []string{`>Micro</`, `<summary>to Asim &amp; Co</summary>`, `agent@micro.test`, owner + `+brief@micro.test`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
	for _, to := range []string{"someone@else.test", owner + "+brief@else.test"} {
		got := addressLine(owner, thread.Message{To: to})
		if !strings.Contains(got, "<summary>to "+to+"</summary>") {
			t.Errorf("unexpected recipient label: %s", got)
		}
	}
}

func TestOutgoingChatIsReadAndHistoricalArrivalKeepsTime(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	at := time.Now().Add(-24 * time.Hour)
	e := event.Record{Service: "chat", Account: "owner", Resource: "id"}
	m := &service.SourceMessage{Ref: "ref", Conversation: "chat", Text: "my words", From: "owner@example.com", Direction: "out", At: at}
	if err := cacheArrival(e, m, true); err != nil {
		t.Fatal(err)
	}
	th := thread.ByRef("owner", "ref")
	if !th.Updated.Equal(at) || thread.Unread(*th) {
		t.Fatalf("incorrect historical state: %+v", th)
	}
}

func TestArrivalReadsThroughServiceAPIOnlyDuringIndexing(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := service.Register(chat.Spec); err != nil {
		t.Fatal(err)
	}
	id, err := chat.KeepSaved("project-owner", chat.Said{Conv: "xmpp_conversation", From: "sender@example.com", To: "owner@example.com", Text: "stored source"})
	if err != nil {
		t.Fatal(err)
	}
	e := event.Record{Type: event.ChatRecorded, Service: "chat", Account: "project-owner", Resource: id}
	if err := indexArrival(e); err != nil {
		t.Fatal(err)
	}
	th := thread.ByRef("project-owner", id)
	if th == nil {
		t.Fatal("arrival was not projected")
	}
	// The source can disappear while the cached page still loads. Its deletion
	// fact, rather than an on-demand join, is responsible for invalidation.
	chat.Forget("project-owner")
	if got := thread.Messages("project-owner", th.ID, 0); len(got) != 1 || got[0].Text != "stored source" {
		t.Fatalf("%+v", got)
	}
}

func TestRepairCachedHTMLMailInPlace(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "repair-html-owner"
	const ref = "<repair-html-fixture@example.test>"
	const body = `<!-- mailer --><!doctype html><html xmlns="http://www.w3.org/1999/xhtml"><head><style>hidden CSS</style></head><body><p>Actual email content</p></body></html>`
	if err := service.Register(mail.Spec); err != nil {
		t.Fatal(err)
	}
	if err := mail.SendMessageTo(mail.Delivery{ToID: owner, FromID: "sender@example.test", Body: body, MessageID: ref}); err != nil {
		t.Fatal(err)
	}
	stored := mail.FindMessageByMessageID(ref)
	if stored == nil {
		t.Fatal("missing source")
	}
	at := time.Now().Add(-time.Hour)
	e := event.Record{Service: "mail", Account: owner, Resource: stored.ID, Version: "1"}
	if err := cacheArrival(e, &service.SourceMessage{Ref: ref, Conversation: "old-html", Text: "hidden CSS Actual email content", HTML: `<p>&lt;!DOCTYPE html&gt; xmlns=“http://www.w3.org/1999/xhtml”</p>`, Subject: "Security notification", From: "sender@example.test", At: at}, true); err != nil {
		t.Fatal(err)
	}
	th := thread.ByRef(owner, ref)
	thread.MarkSeen(owner, th.ID)
	if err := thread.SetSaved(owner, th.ID, true); err != nil {
		t.Fatal(err)
	}
	before := thread.Messages(owner, th.ID, 0)[0]
	if err := repairAccountMailHTML(owner); err != nil {
		t.Fatal(err)
	}
	messages := thread.Messages(owner, th.ID, 0)
	if len(messages) != 1 || messages[0].ID != before.ID || messages[0].SourceHTML != "<p>Actual email content</p>" || strings.TrimSpace(messages[0].Text) != "Actual email content" || messages[0].Source.Version != "1" {
		t.Fatalf("unexpected repair: %+v", messages)
	}
	after := thread.Get(owner, th.ID)
	if !after.Saved || thread.Unread(*after) || !after.Updated.Equal(at) || after.Subject != "Security notification" || stored.Body != body {
		t.Fatalf("repair changed retained state: %+v", after)
	}
	if got := mailBody("other", messages[0]); got != "" {
		t.Fatal("foreign cached mail exposed")
	}
	if got := mailBody(owner, messages[0]); got != "<p>Actual email content</p>" {
		t.Fatalf("web body: %q", got)
	}
}
