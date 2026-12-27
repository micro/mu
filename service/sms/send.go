package sms

// One send path, used by the tool, the page and anything else that ever wants
// to text somebody.
//
// It is one function on purpose. Every rule this service has is a rule about
// sending, and a second path that skipped one of them would not look like a
// bug until the bill arrived — so there is nowhere to skip them from.

import (
	"fmt"
	"strings"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/quota"
	"mu/internal/userdb"
)

// Send texts somebody, charging the caller for what it costs.
//
// The order matters. Everything that can refuse does so before the provider is
// called, because after that the money is spent whatever we decide; and the
// charge lands after the provider accepts, because charging for a message that
// was never sent is the one failure a caller cannot check for themselves.
func Send(owner, to, text string) (*Message, error) {
	return SendOn(ChannelSMS, owner, to, text)
}

// SendOn is Send, on a named channel.
//
// Send stays as the name of the ordinary case, because a text is what almost
// every caller wants and threading a channel through them all to say so would
// be noise. Everything either channel needs is in here — the refusals are the
// same refusals, and the four things that differ are read from the channel
// rather than branched on at each site.
func SendOn(channel Channel, owner, to, text string) (*Message, error) {
	return sendMessage(channel, owner, to, text, "")
}

// ReplyOn is only for the agent event consumer. Its durable event receipt
// reserves execution before sending. Separate arrivals can have identical replies.
func ReplyOn(channel Channel, owner, to, text, arrival string) (*Message, error) {
	if arrival == "" {
		return nil, fmt.Errorf("missing incoming message")
	}
	return sendMessage(channel, owner, to, text, arrival)
}

func checkReply(channel Channel, owner, number, arrival string) error {
	r, err := userdb.Get(ns, owner, msgs, arrival)
	if err != nil || r == nil || r.Owner != owner || r.Data["direction"] != "in" || r.Data["verified_owner"] != true || r.Data["channel"] != string(channel) || r.Data["number"] != number {
		return fmt.Errorf("invalid incoming message")
	}
	if known, ok := KnownSender(number); !ok || known != owner {
		return fmt.Errorf("sender no longer verified")
	}
	prior, err := userdb.List(ns, owner, msgs, "mine", map[string]interface{}{"reply_to": arrival}, "", "", 1)
	if err != nil {
		return err
	}
	if len(prior) > 0 {
		return fmt.Errorf("already answered incoming message")
	}
	return nil
}

func sendMessage(channel Channel, owner, to, text, arrival string) (*Message, error) {
	if channel == ChannelWhatsApp && !WhatsAppEnabled() {
		return nil, fmt.Errorf("WhatsApp is disabled on this instance")
	}
	if !channel.Known() {
		return nil, fmt.Errorf("%q is not a channel this instance sends on", string(channel))
	}
	if owner == "" {
		return nil, fmt.Errorf("sign in to send a message")
	}
	if !ConfiguredFor(channel) {
		if channel == ChannelWhatsApp {
			return nil, fmt.Errorf("this instance has no WhatsApp sender — an operator sets TWILIO_WHATSAPP_FROM")
		}
		return nil, fmt.Errorf("this instance has no number to send from")
	}

	number := e164(to)
	if number == "" {
		return nil, fmt.Errorf("%q is not a phone number in international format — use +447700900123", to)
	}
	if OursOn(channel, number) {
		return nil, fmt.Errorf("that is this instance's own number")
	}

	text = strings.TrimSpace(text)
	if text == "" {
		return nil, fmt.Errorf("there is nothing to send")
	}
	if limit := maxBodyFor(channel); len(text) > limit {
		return nil, fmt.Errorf("that is %d characters; a %s message is %d at most here",
			len(text), channel.Label(), limit)
	}
	// Segments are how a text is billed and are not a thing WhatsApp has: one
	// message costs one conversation whatever its length. Counting them anyway
	// and charging per segment would bill a paragraph five times for something
	// the provider charged once.
	segments := 1
	if channel == ChannelSMS {
		segments = Segments(text)
		if segments > maxSegments {
			return nil, fmt.Errorf("that would be sent as %d messages and charged as %d — keep it under %d characters",
				segments, segments, maxSegments*153)
		}
	}

	if OptedOut(number) {
		// Not an error the caller can work around, and it should not read like
		// one they should retry.
		return nil, fmt.Errorf("%s has asked not to receive messages from this instance", number)
	}
	// Country routing is about which of this instance's numbers can reach a
	// handset, which is a carrier question. A WhatsApp sender is one number
	// registered against a business and reaches every country the same way, so
	// the allowlist would refuse ordinary messages for a reason that does not
	// apply to them.
	if channel == ChannelSMS && !countryAllowed(number) {
		return nil, fmt.Errorf("this instance does not send to %s — ask the operator to allow that country code", number)
	}
	// And the one rule that is a rule rather than a value. See window.go.
	if channel == ChannelWhatsApp {
		if open, why := windowOpen(owner, number); !open {
			return nil, fmt.Errorf("%s", why)
		}
	}
	if KnownOnly() && !Known(owner, number) {
		return nil, fmt.Errorf("this instance only sends to numbers you already know: add %s to your "+
			"contacts first, or verify it as your own", number)
	}
	if arrival != "" {
		if err := checkReply(channel, owner, number, arrival); err != nil {
			return nil, err
		}
	} else if Repeated(owner, number, text) {
		return nil, fmt.Errorf("that exact message went to %s a moment ago", number)
	}
	// After the caller's own mistakes, because this one is the operator's: a
	// country with no number here is not something the caller did wrong.
	if channel == ChannelSMS && messagingService() == "" && FromFor(number) == "" {
		return nil, fmt.Errorf("this instance has no number in that country to text %s from", number)
	}
	limit := LimitOn(channel, owner)
	if limit == 0 {
		return nil, fmt.Errorf("this instance is not sending %s at the moment", channel.Things())
	}
	// NoLimit means this account is not capped — the operator and the agent,
	// who are not capped for the same reason they are not charged.
	if limit != quota.NoLimit {
		if n := SentTodayOn(channel, owner); n >= limit {
			return nil, fmt.Errorf("that is %d %s in a day, which is this account's limit. %s",
				n, channel.Things(), raiseIt(channel))
		}
	}

	// The same gate mail has, for the same reason. What leaves here leaves on
	// this instance's number, and a number that gets reported for spam carries
	// every other account's messages down with it — the same shared thing a
	// domain is in service/mail/outbound.go, and no balance repairs either one.
	//
	// So an account nobody has vouched for may answer a number it knows and may
	// not cold-call a stranger. Known() is already the test for that: a contact,
	// a number verified as their own, or one that has written in. Trusted is
	// auth's — an admin, an approved account, a verified address, or money the
	// account put in.
	//
	// Price and the daily limit do not cover this. They bound what one account
	// spends, not what a hundred of them do, and a new account arrives with a
	// hundred credits, which is five strangers texted before it has told us
	// anything about itself.
	//
	// Last of the refusals, and after the operator's switches rather than with
	// the other rules about the recipient. Every reason above it is either more
	// specific or more actionable — the message is a duplicate, the instance is
	// not sending at all, the account is over its cap for the day — and telling
	// somebody to verify their email address when the real answer is that
	// sending is switched off is advice that does not work.
	if !Known(owner, number) && !auth.Trusted(owner) {
		return nil, fmt.Errorf("this account cannot message %s yet — it is not in your contacts and has "+
			"not written to you, and messages leaving here go out on this instance's own number. "+
			"Verify your email address in your Account, or add credit to your Balance, and it will", number)
	}

	// Priced per segment, because that is how it is billed to us. A caller who
	// writes a long message pays for a long message.
	op := opFor(channel)
	var reservations []func(bool) error
	sent := false
	defer func() {
		for _, settle := range reservations {
			if err := settle(sent); err != nil {
				logCharge(owner, err)
			}
		}
	}()
	for i := 0; i < segments; i++ {
		settle, err := quota.Reserve(owner, op)
		if err != nil {
			return nil, err
		}
		reservations = append(reservations, settle)
	}

	id, err := sendOn(channel, number, text)
	if err != nil {
		return nil, err
	}

	sent = true

	// The provider's id goes on the record beside this record's own, rather
	// than on top of it. It used to be assigned to m.ID on the way out and
	// never stored, so the same field was the provider's id to whoever had just
	// sent a message and this record's id to whoever read the history back —
	// and a delivery receipt, which names the provider's id and nothing else,
	// had nothing to match against.
	m := storeMessage(channel, owner, "out", number, text, segments, id, false, arrival)
	noteSend(owner, m.ID, id)
	return m, nil
}

// logCharge notes a charge that did not land after a message went out. Rare and
// worth seeing: it means somebody got a text this instance paid for and the
// account did not.
func logCharge(owner string, err error) {
	app.Log("sms", "charging %s for a sent message: %v", owner, err)
}

// raiseIt says what to do about a limit, which is the half the refusal was
// missing.
//
// "That is the limit for this account" is a true sentence that leaves somebody
// looking at a wall. An operator can change the number and had no way of
// knowing which one; anybody else is waiting for a clock and had no idea how
// long. Both are one sentence away from being able to act.
func raiseIt(channel Channel) string {
	key := "SMS_DAILY_LIMIT"
	if channel == ChannelWhatsApp {
		key = "WHATSAPP_DAILY_LIMIT"
	}
	return "The allowance is a rolling day, so the oldest one drops off in under " +
		"24 hours. An operator raises it with " + key + " in /admin/config."
}
