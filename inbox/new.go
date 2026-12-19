package inbox

// Writing one yourself.
//
// The inbox could read and it could answer, and it could not start anything.
// That is a strange mailbox: half of what anybody does in one is write the
// first message.
//
// # It does not write it for you
//
// There was a second button here. **Draft** ran the agent over an instruction
// and filled the boxes; **Send** put it in the post. The argument was that the
// moment worth having an agent for is the one where the page is blank.
//
// It is gone, and the reason is what this page is for. The inbox is triage —
// read what came in, say something, hand work to an agent, send mail out. Every
// one of those is a decision. Writing the words is not the part anybody was
// stuck on, and a text box asking what to say, above four suggestion chips,
// made a page about deciding look like a page about composition. It also cost a
// credit and a model call to produce a paragraph you then edited.
//
// Handing work to an agent is still here and is the thing that was actually
// wanted: it is act.go, on a conversation, where there is something to act on.
//
// # Why this imports the mail service
//
// Because sending mail needs it. inbox/doc.go says this package takes internal/
// and nothing that consumes tools, and service/mail is neither — it is a
// service, it provides tools rather than consuming them, and it imports nothing
// but internal/, so there is no cycle to break and no hook to justify.
// hooks.go's own rule applies: prefer a plain import, and take the hook only
// when you cannot have one. Here we can.
//
// # Where the sent message goes
//
// Into internal/thread, keyed on the Message-ID it went out with. That is the
// same key agent/mail derives from a reply's In-Reply-To, so when they write
// back the answer lands on this conversation rather than starting a second one.
// Sending is how a thread begins; nothing else had to change for the reply to
// find it.

import (
	"crypto/rand"
	"encoding/hex"
	"html"
	"net/http"
	"net/url"
	"strings"
	"time"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/notes"
	"mu/internal/thread"
	"mu/service/contacts"
	"mu/service/mail"
	"mu/service/sms"
	"mu/service/tasks"
)

// bodyLimit bounds one message. A mail nobody would read is not a mail this
// form needs to be able to send.
const bodyLimit = 40000

// NewHandler serves /inbox/new.
//
// Not a constructor, despite the shape. A handler is named for the page it
// serves — see the naming rules — and the page is /inbox/new, which is what a
// mail client calls the thing this does. It was Compose, which is the verb for
// the half that has gone: there is no drafting here any more, only a blank
// message and a Send.
func NewHandler(w http.ResponseWriter, r *http.Request) {
	_, acc, err := auth.RequireSession(r)
	if err != nil {
		app.RedirectToLogin(w, r)
		return
	}

	f := form{
		To:      strings.TrimSpace(r.FormValue("to")),
		Mode:    r.FormValue("mode"),
		Subject: strings.TrimSpace(r.FormValue("subject")),
		Body:    r.FormValue("body"),
		On:      strings.TrimSpace(r.FormValue("on")),
		// A kind is a vocabulary this page published — three values, all of them
		// on the picker above the form — which is what a URL query is for. What
		// gets typed into the boxes is not, and does not travel that way.
		Kind: kindOf(r.FormValue("kind")),
	}
	if f.Mode == "" {
		if f.To == "" && f.On == "" {
			f.Mode = "assistant"
		} else {
			f.Mode = "email"
		}
	}
	if f.Mode != "assistant" && f.Mode != "email" {
		app.BadRequest(w, r, "Choose Assistant or Mail")
		return
	}

	if f.Kind != kindNote && f.Kind != kindTask {
		f.Kind = kindMessage
	}
	// A reply is always a message. The kind picker is for something you are
	// starting; answering a conversation has already decided what it is, and
	// offering to turn the reply into a note would be a control that throws the
	// thing you were answering away.
	if f.On != "" {
		f.Kind = kindMessage
	}

	// Retired compose modes belong to their focused services. Keep POST
	// compatibility for existing clients, but offer only communication here.
	if r.Method == http.MethodGet && f.On == "" {
		switch f.Kind {
		case kindNote:
			http.Redirect(w, r, "/notes", http.StatusSeeOther)
			return
		case kindTask:
			http.Redirect(w, r, "/work?view=new", http.StatusSeeOther)
			return
		}
	}
	// A conversation somebody else's id names is not a conversation. Checked on
	// the way in rather than at the point it is written, so a forged id is a
	// blank form and never a message filed onto a stranger's thread.
	if f.On != "" {
		if target := thread.Get(acc.ID, f.On); target == nil || target.Imported {
			f.On = ""
		}
	}
	if len(f.Body) > bodyLimit {
		f.Body = f.Body[:bodyLimit]
	}

	if r.Method != http.MethodPost {
		auth.SetCSRFCookie(w, r)
		if app.WantsJSON(r) {
			app.RespondJSON(w, map[string]string{"to": f.To, "subject": f.Subject, "on": f.On, "body": f.Body, "kind": f.Kind})
			return
		}
		writeOne(w, r, acc.ID, f)
		return
	}
	if !auth.StrictCSRF(r) {
		app.Forbidden(w, r, "that request did not carry a valid token")
		return
	}

	// A contact's Message action opens a prefilled editor. It never sends.
	if r.PostForm.Get("action") == "compose" {
		w.Header().Set("Cache-Control", "private, no-store")
		writeOne(w, r, acc.ID, form{Mode: "email", Kind: kindMessage, To: f.To})
		return
	}

	sent(w, r, acc.ID, f)
}

// form is what is in the boxes, carried back when a send is refused.
//
// A struct rather than four arguments because every one of them survives that:
// a form that empties itself on a bad address is a form that eats your work.
type form struct {
	Mode    string
	To      string
	Subject string
	Body    string
	Problem string
	Done    string
	// Kind is what is being written: a message, a note or a task.
	//
	// One form for three things rather than three pages, because the decision
	// "which of these is it" is the one people put off — and a page per kind
	// makes them decide before they have written the sentence. The fields are
	// nearly the same in all three: a title and some text, plus an address when
	// it is going to somebody.
	Kind string
	// On is the conversation this answers, when it is one.
	//
	// A reply is a message with a thread already chosen, and that is the whole
	// difference from a new one. Without it a reply filed itself as its own
	// conversation and the page showed two: what they wrote, and what you sent
	// back, side by side, neither knowing about the other.
	On string
}

// sent puts it in the post and writes it down.
//
// Or writes it down and posts it nowhere, which is what a note and a task are.
// Each goes to the service that already owns it — internal/notes, service/tasks
// — rather than into a store of this page's own. See kinds.go: the inbox is a
// composition over those, and a second copy here would be a second answer to
// what a note says.
func sent(w http.ResponseWriter, r *http.Request, accountID string, f form) {
	if f.Mode == "assistant" && (f.On == "" || (replyTarget(accountID, f) != nil && replyTarget(accountID, f).Client == thread.WebClient)) {
		sendAssistant(w, r, accountID, f)
		return
	}
	switch f.Kind {
	case kindNote:
		saveNote(w, r, accountID, f)
		return
	case kindTask:
		saveTask(w, r, accountID, f)
		return
	}

	switch {
	case f.To == "":
		f.Problem = "who is it to?"
		writeOne(w, r, accountID, f)
		return
	case strings.TrimSpace(f.Body) == "":
		f.Problem = "there is nothing in it yet"
		writeOne(w, r, accountID, f)
		return
	}

	// A person, resolved to an address at the last moment.
	//
	// The To box may hold @someone, which is what the Write button on a profile
	// puts there. That button used to carry the address itself — printed on the
	// page beside it and again in the link — and /@somebody is public, so every
	// account's mailbox was published to anybody who opened it or anything that
	// crawled it. The shortcut is worth keeping; publishing the address is not.
	//
	// Resolved here rather than when the form is drawn, so the address never
	// reaches the sender's browser at all. An @name nobody here answers to is
	// refused by name — an unhelpful "no such address" would be about a string
	// the sender never typed.
	if strings.HasPrefix(f.To, "@") {
		to, ok := addressOfPerson(f.To)
		if !ok {
			f.Problem = "nobody here is called " + f.To
			writeOne(w, r, accountID, f)
			return
		}
		f.To = to
	}

	// Deliver is the one way a message goes anywhere, and every rule about who
	// may send what is inside it — the gate, the charge, the provider, and the
	// branch on where the recipient actually is. A second path here that
	// skipped one of them would not look like a bug until the damage was done.
	// See service/mail/deliver.go.
	//
	// This called ReplyOut, which is the half of it for mail *leaving* — so
	// writing to somebody on this instance, or to your own agent, was refused
	// with "that is on this instance, that is not mail leaving it". Every other
	// door routed; the one a person types into did not.
	name := ""
	if acc, err := auth.GetAccount(accountID); err == nil {
		name = acc.Name
	}
	// The chain, when this is a reply. Without it the answer arrives at the
	// other end as a brand new conversation sitting next to the thread it
	// answers — which is what /inbox did: it called SendOut with an empty
	// replyTo and there was no references argument to pass anyway.
	// Delivered by whichever door the conversation is on, not by whichever one
	// this page was built for.
	//
	// One compose screen, one entry point, and the record decides the
	// transport. The alternative was a second form somewhere else that also
	// sends things, which is how a service ends up with two send paths and only
	// one of them counting the daily cap.
	if th := replyTarget(accountID, f); th != nil && onAPhone(th.Client) {
		sendText(w, r, accountID, f)
		return
	}

	inReplyTo, references := threadChain(accountID, f.On)
	f.Subject = replySubject(f.Subject, inReplyTo)
	messageID, err := mail.Deliver(mail.Outgoing{
		FromID: accountID, Display: name, To: f.To,
		Subject: f.Subject, Body: f.Body,
		InReplyTo: inReplyTo, References: references,
	})
	if err != nil {
		f.Problem = err.Error()
		writeOne(w, r, accountID, f)
		return
	}

	id := record(accountID, messageID, f)
	// Back to the conversation when there was one, because that is where the
	// answer now is. Sending from a reply and landing on the inbox list means
	// looking for the thread you were just reading.
	if f.On != "" {
		http.Redirect(w, r, "/inbox?id="+url.QueryEscape(f.On), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/inbox?id="+url.QueryEscape(id), http.StatusSeeOther)
}

// addressOfPerson turns @someone into the address their mail arrives at.
//
// Only for accounts on this instance, which is the only kind of name an @
// could refer to. It is deliberately not exposed anywhere a page can call it:
// the point of naming people rather than addressing them is that the address
// stays on the server.
func addressOfPerson(at string) (string, bool) {
	id := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(at, "@")))
	if id == "" {
		return "", false
	}
	acc, err := auth.GetAccount(id)
	if err != nil || acc == nil {
		return "", false
	}
	return mail.EmailForUser(acc.ID, mail.ConfiguredDomain()), true
}

// whoIsHere is the datalist behind the To box: everyone on this instance.
//
// The field already took a handle — addressOfPerson resolves one, and has since
// the Write button on a profile started putting @name in here — but nothing on
// the page said so. A bare box labelled To, on a product whose whole point is
// that you can write to an agent, asks a question it does not answer: who can I
// write to, and how do I spell them?
//
// A datalist rather than a picker, because the answer is not a closed set. An
// email address is a perfectly good value here and always was; suggesting the
// local names does not stop anybody typing one. That is the whole reason this
// is not a <select>.
//
// Agents are in it. They are accounts — acc.Agent marks one — and an agent is
// the recipient somebody on a fresh instance is most likely to want, since it
// is the one correspondent guaranteed to exist. Labelled so, because "who is
// this" is the question the list is answering and a name alone does not say
// whether it is a person or a program.
//
// Read from auth rather than from mu/agent: agent imports inbox, so this
// package cannot import it back. An account knows it is an agent, which is the
// fact needed here anyway.
func whoIsHere(accountID string) string {
	var b strings.Builder
	b.WriteString(`<datalist id="ib-to-list">`)
	for _, acc := range auth.AllAccounts() {
		if acc == nil || acc.ID == accountID {
			continue
		}
		label := acc.Name
		if label == "" {
			label = acc.ID
		}
		if acc.Agent {
			label += " — agent"
		}
		b.WriteString(`<option value="` + html.EscapeString(acc.ID) +
			`" label="` + html.EscapeString(label) + `">`)
	}
	for _, c := range contacts.List(accountID) {
		if c.Email != "" {
			b.WriteString(`<option value="` + html.EscapeString(c.Email) + `" label="` + html.EscapeString(c.Name) + `"></option>`)
		}
	}
	b.WriteString(`</datalist>`)
	return b.String()
}

// record files what was sent as a conversation, keyed so the reply joins it.
func record(accountID, messageID string, f form) string {
	th := replyTarget(accountID, f)
	if th == nil {
		key := messageID
		if key == "" {
			// Nothing to thread on, so it is at least its own conversation rather
			// than landing in somebody else's.
			key = "sent " + f.To + " " + f.Subject
		}
		th = thread.Open(accountID, mailClient, key)
	}
	if th == nil {
		return ""
	}
	// The body alone. The subject went in front of it, so a conversation showed
	// its subject as the heading and again at the top of every message — see
	// thread.Name, which is how a conversation is named without writing the name
	// into what somebody said.
	thread.Name(accountID, th.ID, strings.TrimPrefix(f.Subject, "Re: "))
	// No From, so it is the owner speaking and is read the moment it is
	// written — see thread.Add. Ref is the Message-ID, which is also what stops
	// a bounce or a copy of this arriving back and being recorded twice.
	thread.Add(thread.Message{Thread: th.ID, Account: accountID, Text: f.Body, Ref: messageID})
	thread.Join(accountID, th.ID, thread.Party{Kind: thread.RolePerson, Key: f.To})
	return th.ID
}

// threadChain is what a reply has to name to be threaded by the other side:
// the Message-ID of the message being answered, and every id the conversation
// has carried, oldest first.
//
// It comes off thread.Message.Ref, which is where the mail client records the
// Message-ID of anything that arrived or was sent. A conversation with no mail
// in it — a chat, a WhatsApp exchange — has no refs, and both come back empty,
// which is the right answer: there is no chain to join.
//
// The parent is the newest message that has an id — not the newest message,
// which may be the agent's own answer recorded without one, and not the oldest,
// which would thread the whole conversation under its opening message and lose
// the ordering a client draws from the chain.
//
// thread.Messages is oldest first, and a limit takes the newest N of them in
// that order — so the slice is already the order a References header wants, and
// the parent is the last id in it.
func threadChain(accountID, threadID string) (inReplyTo, references string) {
	if threadID == "" {
		return "", ""
	}
	var refs []string
	for _, m := range thread.Messages(accountID, threadID, chainDepth) {
		if m.Ref != "" {
			refs = append(refs, m.Ref)
		}
	}
	if len(refs) == 0 {
		return "", ""
	}
	return refs[len(refs)-1], strings.Join(refs, " ")
}

// chainDepth bounds how far back a References header reaches. Long enough for
// any conversation somebody is actually reading; short enough that a header
// does not grow without limit on a thread that has run for months — which is
// the failure mode References has, and why clients truncate it too.
const chainDepth = 40

// replySubject keeps a thread's subject recognisable.
//
// A client threads on the headers, not the subject — but a person scanning a
// mailbox reads the subject, and an answer titled the same as the question
// reads as a separate message from the same person. One "Re: ", never stacked:
// "Re: Re: Re:" is what happens when each end adds its own.
func replySubject(subject, inReplyTo string) string {
	subject = strings.TrimSpace(subject)
	if inReplyTo == "" || subject == "" {
		return subject
	}
	if strings.HasPrefix(strings.ToLower(subject), "re:") {
		return subject
	}
	return "Re: " + subject
}

// replyTarget is the conversation a reply belongs on, or nil for a new message.
//
// Re-checked here rather than trusted from the form, because this is the call
// that writes: NewHandler cleared a bad id on the way in, and a second look
// costs a map lookup and means the write cannot be reached with an id that was
// never checked.
func replyTarget(accountID string, f form) *thread.Thread {
	if f.On == "" {
		return nil
	}
	return thread.Get(accountID, f.On)
}

// mailClient is what the record calls a mail conversation. The same string
// agent/mail uses, so a sent message and the reply to it are one conversation
// on one client rather than two — it is a constant here rather than an import
// because agent/mail consumes tools and this package does not import those.
const mailClient = "mail"

// writeOne renders the form.
func writeOne(w http.ResponseWriter, r *http.Request, accountID string, f form) {
	if app.WantsJSON(r) && f.Problem != "" {
		app.BadRequest(w, r, f.Problem)
		return
	}
	if r.PostFormValue("inline") == "1" && f.On != "" && thread.Get(accountID, f.On) != nil {
		view := r.Clone(r.Context())
		u := *r.URL
		u.Path = "/inbox"
		u.RawQuery = url.Values{"id": {f.On}}.Encode()
		view.URL = &u
		conversation(w, view, accountID, f.On, f)
		return
	}

	var b strings.Builder
	b.WriteString(`<div class="page-stack">` + app.PageControls(inboxDescription, "", ""))
	b.WriteString(`<div class="ib page-col">`)
	if f.On != "" {
		b.WriteString(app.Actions(app.TextLink("Back to the conversation", "/inbox?id="+url.QueryEscape(f.On))))
	} else {
		b.WriteString(`<div class="form-actions"><a href="/inbox">Inbox</a><a href="/contacts" target="_blank" rel="noopener">Address book</a></div>`)
	}

	// A text has no subject and no address on either end. The same screen, told
	// what it is writing by the conversation it is answering — rather than a
	// second compose page that also sends things.
	texting, channel := false, sms.ChannelSMS
	if th := replyTarget(accountID, f); th != nil && onAPhone(th.Client) {
		texting = true
		if th.Client == thread.WhatsAppClient {
			channel = sms.ChannelWhatsApp
		}
	}
	if texting {
		from := sms.From()
		if channel == sms.ChannelWhatsApp {
			if senders := sms.SendersFor(channel); len(senders) > 0 {
				from = senders[0]
			}
		}
		b.WriteString(`<p class="ib-from-line">` + html.EscapeString(channel.Label()) +
			` to <code>` + html.EscapeString(f.To) + `</code> from <code>` +
			html.EscapeString(from) + `</code></p>`)
	}

	// What is being written, decided before anything says who it is from: a note
	// and a task go to nobody, so there is no From to print. It said
	// "From alice@localhost" over a note form, which is the page describing a
	// message while showing something that is not one.
	writing := f.Kind
	if writing == "" {
		writing = kindMessage
	}

	// Names inside, addresses outside.
	//
	// This said "From asim@micro.mu" whoever the message was for, including
	// somebody two rows away in the same directory. Within one instance the
	// domain is a routing fact and not part of who anybody is — it is the same
	// on both ends, so printing it says nothing and reads like posting a letter
	// to your flatmate. It is the identity the moment the message leaves, and
	// then it is shown.
	if writing != kindMessage || f.Mode == "assistant" {
		// Nowhere to send it, so nothing to say about where it is from.
	} else if texting {
		// Said above, with the number it goes to.
	} else if _, local := addressOfPerson(f.To); local && f.To != "" {
		b.WriteString(`<p class="ib-from-line">From <code>` +
			html.EscapeString(accountID) + `</code></p>`)
	} else if from := mail.EmailForUser(accountID, mail.ConfiguredDomain()); from != "" {
		b.WriteString(`<p class="ib-from-line">From <code>` + html.EscapeString(from) + `</code></p>`)
	}
	if f.On != "" && !texting && f.Mode != "assistant" {
		b.WriteString(`<p class="ib-from-line">Replying to <code>` +
			html.EscapeString(f.To) + `</code> — this lands on the same conversation.</p>`)
	}
	if f.Problem != "" {
		b.WriteString(`<p class="ib-ask-problem">` + html.EscapeString(f.Problem) + `</p>`)
	}

	b.WriteString(`<form class="form" data-inbox-compose method="post" action="/inbox/new">`)
	b.WriteString(`<input type="hidden" name="_csrf" value="` + html.EscapeString(auth.CSRFToken(r)) + `">`)
	if f.On != "" {
		b.WriteString(`<input type="hidden" name="on" value="` + html.EscapeString(f.On) + `"><input type="hidden" name="mode" value="` + html.EscapeString(f.Mode) + `">`)
	}
	// text, not email. The field takes a handle as readily as an address —
	// addressOfPerson resolves one — and type=email calls a handle invalid,
	// which it is, right up until the moment it is the thing you meant to type.
	// It was prefilled with "@asim" from the directory, so the browser was
	// being handed a value it would refuse.
	//
	// And shown without the @, because inside one instance a name is a name.
	b.WriteString(`<input type="hidden" name="kind" value="` + html.EscapeString(writing) + `">`)
	if writing == kindMessage && f.On == "" {
		assistant, email := "", ""
		if f.Mode == "assistant" {
			assistant = " checked"
		} else {
			email = " checked"
		}
		b.WriteString(`<fieldset class="segmented-control"><legend class="sr-only">Send to</legend><label><input class="sr-only" type="radio" name="mode" value="assistant"` + assistant + `>Assistant</label><label><input class="sr-only" type="radio" name="mode" value="email"` + email + `>Mail</label></fieldset>`)
	}

	if writing != kindMessage {
		// A note and a task go to nobody, so there is no address to ask for. The
		// title is the same field the subject is, because it is the same thing:
		// what this is called.
		placeholder := "What the note is called"
		if writing == kindTask {
			placeholder = "What needs doing"
		}
		b.WriteString(`<input class="ib-field" type="text" name="subject" required placeholder="` +
			placeholder + `" value="` + html.EscapeString(f.Subject) + `">`)
	} else if texting {
		// The number is the conversation. Editable would mean this one screen
		// could start a text to anybody, which is sms_send's job and is priced
		// and capped there.
		b.WriteString(`<input type="hidden" name="to" value="` + html.EscapeString(f.To) + `">`)
	} else {
		state := ""
		if f.Mode == "assistant" {
			state = " hidden disabled"
		}
		b.WriteString(`<input class="ib-field" type="text" name="to" aria-label="To" required` + state + ` placeholder="To: @username or name@example.com" ` +
			`list="ib-to-list" autocomplete="off" value="` +
			html.EscapeString(strings.TrimPrefix(f.To, "@")) + `">`)
		b.WriteString(whoIsHere(accountID))
		b.WriteString(`<input class="ib-field" type="text" name="subject" placeholder="Subject" value="` +
			html.EscapeString(f.Subject) + `">`)
	}
	rows, placeholder, verb := "12", "Write it", "Send"
	switch writing {
	case kindNote:
		rows, placeholder, verb = "12", "Write it down", "Save note"
	case kindTask:
		// Three rows. A task is a line about what needs doing, and a twelve-row
		// box invites the whole of the thing rather than the name of it.
		rows, placeholder, verb = "3", "Anything else worth saying about it (optional)", "Add task"
	}
	if texting {
		// Three rows, because a text is short and a twelve-row box invites one
		// that is not — it is charged per segment and refused past three.
		rows, placeholder, verb = "3", "Keep it short — this is charged per segment", "Send text"
	}
	b.WriteString(`<textarea class="ib-field" name="body" rows="` + rows +
		`" placeholder="` + placeholder + `">` + html.EscapeString(f.Body) + `</textarea>`)

	b.WriteString(`<div class="form-actions"><button type="submit">` + verb + `</button>`)
	b.WriteString(`</div></form></div></div>`)

	// Named for what is being written. "New message" over a note form is the
	// page telling you it is doing something other than what it is doing.
	title, desc := "New message", "Write a message"
	switch writing {
	case kindNote:
		title, desc = "New note", "Write something down"
	case kindTask:
		title, desc = "New task", "Something that needs doing"
	}
	if texting {
		title, desc = "Reply on "+channel.Label(), "Send a text"
	}
	app.Respond(w, r, app.Response{Title: title, Description: desc, HTML: b.String()})
}

// sendText answers an SMS conversation with a text.
//
// Through sms.Send, which is where every rule about what a text costs lives —
// the daily cap, the country list, STOP, the charge, the segment limit. A
// second path that skipped any of them would not look like a bug until the
// bill arrived.
func sendText(w http.ResponseWriter, r *http.Request, accountID string, f form) {
	body := strings.TrimSpace(f.Body)
	if body == "" {
		f.Problem = "there is nothing to send"
		writeOne(w, r, accountID, f)
		return
	}
	// Back the way it came. A WhatsApp conversation answered by text arrives on
	// the other person's phone as a second thread from a number they do not
	// recognise, with nothing on it to say why — so the record decides the
	// channel here the same way it decides the transport above.
	channel := sms.ChannelSMS
	if th := replyTarget(accountID, f); th != nil && th.Client == thread.WhatsAppClient {
		channel = sms.ChannelWhatsApp
	}
	if _, err := sms.SendOn(channel, accountID, f.To, body); err != nil {
		f.Problem = err.Error()
		writeOne(w, r, accountID, f)
		return
	}
	// Recorded on the conversation it answers, so the thread reads as one
	// exchange rather than as a text that arrived and an answer that did not.
	//
	// thread.Add directly rather than record(), which names the conversation
	// from a subject and joins a mail address to it — a text has neither, and
	// the thread already has both its name and the number on it.
	if th := replyTarget(accountID, f); th != nil {
		thread.Add(thread.Message{Thread: th.ID, Account: accountID, Text: body})
	}
	http.Redirect(w, r, "/inbox?id="+url.QueryEscape(f.On), http.StatusSeeOther)
}

// saveNote writes a note down. The title and the text, which is what a note is.
//
// Through internal/notes, the store /notes reads, so the note this page writes
// and the note that page shows are the same note. Titles are the key there —
// notes.Add updates an existing one rather than making a second — which is why
// the empty title is refused here rather than defaulted: a note called
// "Untitled" would silently overwrite the last untitled one.
func saveNote(w http.ResponseWriter, r *http.Request, accountID string, f form) {
	title, text := strings.TrimSpace(f.Subject), strings.TrimSpace(f.Body)
	switch {
	case title == "":
		f.Problem = "a note needs a title"
		writeOne(w, r, accountID, f)
		return
	case text == "":
		f.Problem = "there is nothing in it yet"
		writeOne(w, r, accountID, f)
		return
	}
	notes.Add(accountID, title, text)
	http.Redirect(w, r, "/inbox?kind="+kindNote, http.StatusSeeOther)
}

// saveTask adds one piece of work.
//
// Assigned to you. Handing it to an agent is a decision about who does it, and
// it is made on the task — act.go already does that for a conversation — rather
// than in the moment of writing the sentence down, which is the moment this page
// exists to keep cheap.
func saveTask(w http.ResponseWriter, r *http.Request, accountID string, f form) {
	title := strings.TrimSpace(f.Subject)
	if title == "" {
		f.Problem = "a task needs a title"
		writeOne(w, r, accountID, f)
		return
	}
	if _, err := tasks.Create(accountID, title, strings.TrimSpace(f.Body), tasks.Me, time.Time{}); err != nil {
		f.Problem = err.Error()
		writeOne(w, r, accountID, f)
		return
	}
	http.Redirect(w, r, "/inbox?kind="+kindTask, http.StatusSeeOther)
}

// Use the same durable queue as the assistant, without mailing the owner.
func sendAssistant(w http.ResponseWriter, r *http.Request, accountID string, f form) {
	fail := func(message string) { f.Problem = message; writeOne(w, r, accountID, f) }
	if Continue == nil {
		fail("Assistant unavailable. Please try again later.")
		return
	}
	if len([]rune(strings.TrimSpace(f.Body))) == 0 || len([]rune(f.Body)) > 8000 {
		fail("Write a message of up to 8,000 characters.")
		return
	}
	th := replyTarget(accountID, f)
	if th == nil {
		var key [16]byte
		if _, err := rand.Read(key[:]); err != nil {
			fail("Could not start the conversation.")
			return
		}
		th = thread.Open(accountID, thread.WebClient, hex.EncodeToString(key[:]))
	}
	if th == nil {
		fail("Could not start the conversation.")
		return
	}
	f.On = th.ID
	thread.Name(accountID, th.ID, f.Subject)
	if err := Continue(accountID, th.ID, f.Body, "compose:"+th.ID); err != nil {
		fail(err.Error())
		return
	}
	http.Redirect(w, r, "/?session="+url.QueryEscape(th.ID), http.StatusSeeOther)
}
