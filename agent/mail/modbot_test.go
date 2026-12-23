package mail

import (
	"context"
	"fmt"
	"testing"
	"time"

	"mu/internal/auth"
	"mu/internal/service"
	"mu/service/mail"
)

func TestModbotInboxRoundTrip(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("MAIL_DOMAIN", "workspace.test")
	const owner = "private-modbot-fixture"
	auth.SetAccountForTest(&auth.Account{ID: owner, Name: "Owner", Approved: true})
	defer auth.RemoveAccountForTest(owner)
	from := "agent+modbot@" + mail.ConfiguredDomain()
	root := fmt.Sprintf("<notice.%d@workspace.test>", time.Now().UnixNano())
	if err := mail.DeliverHere(mail.Local{From: from, Display: "Modbot", To: owner, Subject: "Notice", Body: "A previous decision", MessageID: root}); err != nil {
		t.Fatal(err)
	}
	ref, err := mail.Deliver(mail.Outgoing{FromID: owner, To: from, Subject: "Re: Notice", Body: "Why?", InReplyTo: root, References: root})
	if err != nil {
		t.Fatal(err)
	}
	stored := mail.FindMessageByMessageID(ref)
	if stored == nil {
		t.Fatal("missing owner reply")
	}
	var rsp service.SourceResponse
	if err := (mail.Server{}).Source(service.WithAccount(context.Background(), owner), &service.SourceRequest{ID: stored.ID}, &rsp); err != nil || rsp.Item == nil {
		t.Fatalf("missing mail source: %v", err)
	}
	m := inbound(owner, rsp.Item)
	if !privateModbotMail(m, rsp.Item.Facts) {
		t.Fatal("Inbox reply was not recognised")
	}
	for i := 0; i < 2; i++ {
		if err := replyToModbot(m); err != nil {
			t.Fatal(err)
		}
	}
	reply := mail.FindMessageByMessageID(modbotReplyID(m))
	if reply == nil || reply.FromID != from || reply.ToID != owner || reply.InReplyTo != ref || reply.ThreadID != stored.ThreadID || reply.Arrival != nil {
		t.Fatal("Modbot did not reply privately on the original mail thread")
	}
}
