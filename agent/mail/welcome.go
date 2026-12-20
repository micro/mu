package mail

// New accounts receive a local welcome explaining the workspace and whether
// the assistant is configured. Keep this deterministic: first-run instructions
// must not promise capabilities that this instance cannot yet provide.

import (
	"fmt"
	"html"
	"strings"
	"time"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/event"
	"mu/internal/model"
	"mu/internal/origin"
	"mu/service/mail"
)

// Welcome starts the greeter. Called at boot, beside Load.
func Welcome() {
	go func() {
		sub := event.Subscribe(event.AccountCreated)
		for e := range sub.Chan {
			id, _ := e.Data["account"].(string)
			name, _ := e.Data["name"].(string)
			if id == "" {
				continue
			}
			greet(id, name)
		}
	}()
}

// greet delivers the message. Local delivery, so it lands in the mailbox, in
// IMAP and — since every local delivery reaches the record — at /inbox.
//
// On every instance, including one with no mail domain set. service/mail says
// what that costs and it is only the outside world: "an inbox, a handle, an
// agent that answers, messages between accounts — works with nothing
// configured at all". The welcome is all four of those. What changes is what
// it can honestly say about addresses, which is welcomeBody's problem.
func greet(accountID, name string) {
	// A Message-ID of our own, so their reply threads onto this conversation
	// rather than starting a second one beside it. ConfiguredDomain here
	// rather than Domain, because this one is a protocol identifier and wants
	// the localhost fallback.
	id := fmt.Sprintf("<welcome.%d.%s@%s>",
		time.Now().UnixNano(), accountID, mail.ConfiguredDomain())

	if err := mail.DeliverHere(mail.Local{
		Display:   "Micro",
		From:      mail.SharedAgentAddress(),
		To:        accountID,
		Subject:   "Welcome to Micro",
		Body:      welcomeBody(accountID, name),
		MessageID: id,
	}); err != nil {
		app.Log("welcome", "could not greet %s: %v", accountID, err)
	}
}

// welcomeBody is the message. HTML, because that is what the inbox renders.
//
// mail.Domain, not mail.ConfiguredDomain: the second answers "localhost" when
// nothing is set, so that the SMTP handshake has a hostname to greet with, and
// the package says in as many words that using it for anything a person reads
// is a bug it has already had — "an instance with no mail server told an agent
// its address was asim@localhost". Here that would be the first sentence of
// the first message somebody ever gets.
func welcomeBody(accountID, name string) string {
	return welcomeBodyWithModel(accountID, name, model.Configured())
}

func welcomeBodyWithModel(accountID, name string, configured bool) string {
	domain := mail.Domain()
	who := strings.TrimSpace(name)
	if who == "" || strings.EqualFold(who, accountID) {
		who = ""
	} else {
		who = " " + firstName(who)
	}

	var b strings.Builder
	fmt.Fprintf(&b, "<p>Hello%s — welcome to Micro.</p>", html.EscapeString(who))
	b.WriteString("<p>Open your apps from " + link("/home") + ", read conversations in " + link("/inbox") + ", or use calendar, docs and files from " + link("/services") + ". Find more apps in " + link("/apps/-/catalog") + ".</p>")
	if configured {
		b.WriteString("<p>Reply here or open " + link("/agent/micro") + " to ask Micro for help. It can use the tools enabled on this server. Model calls and paid services may use credits.</p>")
	} else if acc, err := auth.GetAccount(accountID); err == nil && acc.Admin {
		b.WriteString("<p>The assistant needs an AI provider before it can answer. Set one up at " + link("/admin/config") + " when you’re ready. Your workspace works without it.</p>")
	} else {
		b.WriteString("<p>The assistant is not configured yet. The server operator needs to connect an AI provider before it can answer. Your workspace works without it.</p>")
	}

	// Their address. It is the thing they now have that they did not have an
	// hour ago, and nothing else on the site says it as plainly.
	//
	// Or their handle, on an instance nobody outside can write to. Same
	// sentence, one fewer promise — the tag still names an agent, it just
	// cannot be reached by mail from elsewhere.
	if domain != "" {
		fmt.Fprintf(&b, "<p>You have an address: <code>%s@%s</code>. "+
			"Anything sent there arrives in your inbox here. Add a tag — "+
			"<code>%s+notes@%s</code> — and it is one of your own agents, "+
			"which you can make at %s.</p>",
			html.EscapeString(accountID), html.EscapeString(domain),
			html.EscapeString(accountID), html.EscapeString(domain), link("/agents"))
	} else {
		fmt.Fprintf(&b, "<p>You are <code>%s</code> here. Add a tag — "+
			"<code>%s+notes</code> — and it is one of your own agents, which "+
			"you can make at %s.</p>",
			html.EscapeString(accountID), html.EscapeString(accountID), link("/agents"))
	}

	// And a person, when the agent is not the answer.
	if op := operatorAddress(); op != "" {
		fmt.Fprintf(&b, "<p>If something is broken or you want to ask a person, "+
			"write to <code>%s</code> — that is whoever runs this instance.</p>",
			html.EscapeString(op))
	}

	return b.String()
}

// operatorAddress is where to write to a person, or nothing on an instance
// with nobody running it yet.
//
// Their address here, never the address they signed up with. The first is the
// instance's own and is the one they are contactable on as its operator; the
// second is their personal mail and is not ours to hand out.
func operatorAddress() string {
	op := auth.Operator()
	domain := mail.Domain()
	if op == "" || domain == "" {
		return ""
	}
	return mail.EmailForUser(op, domain)
}

// firstName is what somebody is called, for one greeting. "Asim Aslam" is how
// you address an envelope, not how you say hello.
func firstName(name string) string {
	if i := strings.IndexAny(name, " \t"); i > 0 {
		return name[:i]
	}
	return name
}

// link is an absolute link to a page here, with the address as its text.
//
// Absolute because this is mail: a relative href points at wherever the mail
// client thinks it is, which is nowhere. And the URL as the text, so that the
// plain-text version — which is what reaches internal/thread and so /inbox —
// still carries the address after the tags come off.
func link(path string) string {
	at := strings.TrimSuffix(origin.Self(), "/") + path
	return `<a href="` + html.EscapeString(at) + `">` + html.EscapeString(at) + `</a>`
}
