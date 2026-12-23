package mail

import (
	"crypto/sha256"
	"fmt"
	"strings"

	"mu/agent/modbot"
	"mu/service/mail"
)

// This is an owner-only Inbox exchange. Never admit a tagged message to
// general agent execution, send to a supplied Reply-To or reply to a group.
func privateModbotMail(m mail.InboundMail, facts map[string]interface{}) bool {
	owned, _ := facts["owned"].(bool)
	if !owned || m.Owner == "" || m.MessageID == "" || len(m.Others) != 0 ||
		m.Tag != modbot.ID || !strings.EqualFold(m.To, "agent+modbot@"+mail.ConfiguredDomain()) {
		return false
	}
	m.Tag = ""
	return acceptedInstruction(m, facts)
}

func replyToModbot(m mail.InboundMail) error {
	refs := strings.TrimSpace(m.References)
	if !strings.HasSuffix(refs, m.InReplyTo) {
		refs = strings.TrimSpace(refs + " " + m.InReplyTo)
	}
	answer := modbot.PrivateReply(m.Owner, body(m), refs)
	// DeliverHere does not generate another instruction event. Replaying
	// the same durable arrival produces the same local reply identity.
	return mail.DeliverHere(mail.Local{
		To: m.Owner, From: "agent+modbot@" + mail.ConfiguredDomain(), Display: "Modbot",
		Subject: m.Subject, Body: answer, InReplyTo: m.MessageID,
		References: strings.TrimSpace(refs + " " + m.MessageID),
		MessageID:  modbotReplyID(m),
	})
}

func modbotReplyID(m mail.InboundMail) string {
	sum := sha256.Sum256([]byte(m.Owner + "\x00" + m.MessageID))
	return fmt.Sprintf("<modbot.reply.%x@%s>", sum, mail.ConfiguredDomain())
}
