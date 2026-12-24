package mail

import (
	"context"
	"mu/internal/auth"
	"mu/internal/service"
	"net/mail"
	"strings"
	"testing"
)

func TestIMAPRecipientNameKeepsTaggedAddress(t *testing.T) {
	const owner = "recipient_name_test"
	if err := auth.Create(&auth.Account{ID: owner, Name: "Recipient_Name_Test"}); err != nil {
		t.Fatal(err)
	}

	defer auth.DeleteAccount(owner)
	for _, tag := range []string{"", "brief", "checkin"} {
		m := &Message{ToID: owner, To: owner, Tag: tag}
		name, address := imapDelivered(m)
		local := owner
		if tag != "" {
			local += "+" + tag
		}
		if name != "Recipient_Name_Test" || address != EmailForUser(local, ConfiguredDomain()) {
			t.Fatalf("tag %q: name=%q address=%q", tag, name, address)
		}
	}
}

func TestBriefNamesReachMailClientsAndProjection(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("MAIL_DOMAIN", "micro.test")
	const owner = "brief_names_owner"
	auth.SetAccountForTest(&auth.Account{ID: owner, Name: "Asim"})
	defer auth.RemoveAccountForTest(owner)
	d := Delivery{ToID: owner, Tag: "brief", From: "Micro", FromID: "agent@micro.test", Subject: "Brief", Body: "Good morning", MessageID: "<brief-names@micro.test>"}
	if err := SendMessageTo(d); err != nil {
		t.Fatal(err)
	}
	m := FindMessageByMessageID(d.MessageID)
	if m == nil {
		t.Fatal("missing message")
	}
	wire, err := mail.ReadMessage(strings.NewReader(string(imapRender(m))))
	if err != nil {
		t.Fatal(err)
	}
	for header, want := range map[string]mail.Address{"From": {Name: "Micro", Address: "agent@micro.test"}, "To": {Name: "Asim", Address: owner + "+brief@micro.test"}} {
		got, err := mail.ParseAddress(wire.Header.Get(header))
		if err != nil || *got != want {
			t.Fatalf("%s = %v, %v; want %v", header, got, err, want)
		}
	}
	if envelope := imapEnvelope(m); !strings.Contains(envelope, `(("Micro" NIL "agent" "micro.test"))`) || !strings.Contains(envelope, `(("Asim" NIL "`+owner+`+brief" "micro.test"))`) {
		t.Fatal(envelope)
	}
	var rsp service.SourceResponse
	if err := (Server{}).Source(service.WithAccount(context.Background(), owner), &service.SourceRequest{ID: m.ID}, &rsp); err != nil || rsp.Item == nil || rsp.Item.Facts["from_name"] != "Micro" {
		t.Fatalf("source = %+v, %v", rsp.Item, err)
	}
	var foreign service.SourceResponse
	if err := (Server{}).Source(service.WithAccount(context.Background(), "another-owner"), &service.SourceRequest{ID: m.ID}, &foreign); err != nil || foreign.Item != nil {
		t.Fatalf("foreign source = %+v, %v", foreign.Item, err)
	}
}
