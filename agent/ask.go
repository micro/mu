package agent

// One way in, for every client.
//
// mail and the web page all ended up at
// QueryWithOpts, so the agent itself was never the problem. Everything around
// it was written five times and diverged: three clients kept conversation
// history in a map in memory, keyed by whatever id that service happened to
// use, lost on restart and invisible everywhere else. None of them wrote down
// that the run had happened, so a WhatsApp conversation left no trace on
// /agents. And memory — the durable facts an agent learns about somebody — was
// only ever extracted on the web, so an agent remembered what you typed into a
// browser and forgot everything you said anywhere else.
//
// Ask is the surround, in one place: find the conversation this message
// continues, give the agent what was already said, run it, write the turn down,
// and notice anything worth remembering. A client is left doing the only thing
// it can do — speaking its own protocol, and naming an agent when the address
// or the command already chose one.
//
// Three words that are not the same thing, and are kept apart deliberately:
//
//   History  the turns of one thread. Per thread, per client, persisted.
//   Memory   durable facts about an account, across every client. notes.
//   Context  what is assembled for one run out of both, plus live tool data.
//            Assembled fresh each time, never stored.

import (
	"encoding/json"
	"errors"
	"fmt"
	"mu/internal/app"
	"mu/internal/result"
	"strings"
	"time"

	"mu/agent/modbot"
	"mu/internal/group"
	"mu/internal/notes"
	"mu/internal/pay"
	"mu/internal/quota"
	"mu/internal/safety"
	"mu/internal/thread"
)

// affordable reports whether this account can pay for an answer, and what to
// say if not.
//
// Empty reason when it can. The message names both ways forward the way the
// mail gate does — the balance, and where to add to it — because a refusal
// that does not say what to do next is indistinguishable from the feature
// being broken.
//
// An admin, an agent account and an unmetered instance all pass: Charge
// exempts the first two and OperationCost is zero on a build that does not
// charge, so this only ever stops an ordinary account on a paying instance.
func affordable(accountID string) (string, bool) {
	if !quota.Metered(quota.OpAgentRun) {
		return "", true
	}
	// ok alone decides. CheckQuota returns a non-nil error *because* the
	// balance is short — the error is the refusal, not a failure to work out
	// whether there should be one — so treating err as "let it through" opens
	// the gate on exactly the accounts it exists to stop. It did, until a test
	// with an empty account said so.
	//
	// Admin, agent accounts and an instance that does not charge all come back
	// ok from inside CheckQuota, so this only ever stops an ordinary account
	// on a paying instance.
	ok, _, cost, err := quota.CheckQuota(accountID, quota.OpAgentRun)
	if ok {
		return "", true
	}
	if err != nil {
		return err.Error(), false
	}
	return quota.Shortfall(cost, quota.Available(accountID), accountID), false
}

// errNoConversation is a caller naming a conversation that is not theirs, or is
// not there. Not "forbidden": scoped by account, somebody else's id is not a
// thing that exists here.
var errNoConversation = errors.New("no conversation with that id")

// AskRequest is one message arriving from a client.
type AskRequest struct {
	Session string         // Optional paid access period; never a login session.
	History []QueryMessage // Optional authoritative carrier history, already access-checked.
	Context ClientContext
	Account string
	// Client is which one: web, cli, mail. Named
	// for the directory rather than for an abstraction, because that is the
	// word anybody would use for it.
	Client string
	// Thread is the client's own identifier for the conversation — a channel
	// id, a phone number, the root message id of a mail chain. Opaque here:
	// only the client knows what a conversation is on its own service.
	//
	// Not "session", which already means the chain of turns itself, an SMTP
	// connection, and a login.
	Thread string
	// On names a conversation in the record that the caller already has, by id.
	// Set it and Thread and Ref are not consulted — there is nothing to find.
	//
	// For a surface that is looking at a conversation rather than receiving a
	// message on one: the inbox, where somebody reads an email and tells the
	// agent to do something about it. Without this such a caller has to
	// reconstruct the client's own key for a thread it is holding a pointer to,
	// and get it right, which is how a second way of writing the record starts.
	On   string
	Text string
	// Public skips private context — a group chat is not a DM.
	Public bool
	// Agent names one when the client already decided: a slash command, or
	// agent+news@. Empty means the account's default, which is Micro.
	Agent string
	// System is extra framing for the medium, prepended to the agent's own
	// prompt. Setting it also means the caller has chosen, so the keyword
	// router does not get a second vote — see QueryWithOpts.
	System string
	// Trigger says who set this off, in words, for the run record.
	Trigger string
	// Ref is what the client says this message answers — mail's In-Reply-To
	// and References. Where it matches something recorded, that conversation
	// is continued in preference to whatever is newest on the thread.
	//
	// Read only. It is a chain of ids, not one, and it names other messages —
	// which is why it is not what gets stored against this one. See MessageRef.
	Ref string
	// MessageRef is this message's own identifier on the client, where it has
	// one: mail's Message-ID. Stored against the message, so a later reply
	// naming it finds this conversation, and so that two callers who both saw
	// the same arrival record it once — see thread.Add.
	//
	// It used to be Ref that was written down, which is a different fact said in
	// the same field: the ids a message *answers*, stored as the id a message
	// *is*. Nothing ever matched it — ByRef compares one id at a time and a
	// References header is several — so mail threaded on the agent's replies
	// alone, and two answers to one message shared a "ref" that identified
	// neither.
	MessageRef string
	// AnswerRef is an internal idempotency key for a durable queued outcome.
	AnswerRef string
	// From is who wrote in, where that is not simply the account: a message
	// somebody else sent to an address this account owns.
	From string
	// As is the address this agent answers from, where it has one.
	//
	// Recorded on the answer so "has this agent spoken here" can be asked of
	// one agent rather than of the conversation. Empty everywhere but mail,
	// which is the only client where two agents can be in the same
	// conversation — see AnsweredAs.
	As string

	// FromName is what to call them, where the client knew — a mail display
	// name. It belongs to the party rather than to each message, so it is
	// recorded once against the conversation and not on every line.
	FromName string
	// Via carries anything else the client needs to recognise this
	// conversation later — mail's message ids. Client and Thread are filled
	// in from the fields above, so a caller cannot set one and mean another.
	Via Via
	// Stream reports the answer as it is produced, for a client that can show
	// it arriving — the web streams to the page. An option for the caller and not a fork in
	// the implementation: with nobody listening the same run happens and the
	// same answer comes back, so a streaming client and a quiet one cannot
	// drift apart.
	//
	// Meaningless on mail, which is the one client with nothing to update.
	Stream StreamHooks
}

// Answer is what came back, and where it was written down.
type Answer struct {
	Results []result.Item
	Text    string
	// Flow is the workflow record's id, so a client that later learns delivery
	// failed can mark it against the right run.
	Flow string
	// Thread is the conversation it was recorded on, so a client can note the
	// id its own protocol gave the reply — see Sent.
	Thread string
}

// Read only the recent context window; older messages remain available in Inbox.
const historyTurns = historyMessages

// Ask runs one turn of a conversation and remembers it happened.
func Ask(r AskRequest) (Answer, error) {
	if err := r.Context.validateMessages(); err != nil {
		return Answer{}, err
	}
	if strings.TrimSpace(r.Account) == "" || strings.TrimSpace(r.Text) == "" {
		return Answer{}, nil
	}
	if err := pay.Check(r.Account, r.Agent, r.Session, r.On); err != nil {
		return Answer{}, err
	}
	if r.Session != "" {
		s, err := pay.Read(r.Account, r.Agent, r.Session)
		if err != nil {
			return Answer{}, err
		}
		if r.On == "" {
			r.On = s.Thread
		}
		if r.On == "" {
			th := thread.Open(r.Account, thread.WebClient, "pay:"+r.Session)
			if th == nil {
				return Answer{}, fmt.Errorf("could not open paid conversation")
			}
			r.On = th.ID
		} else {
			th := thread.Get(r.Account, r.On)
			if th == nil || th.Imported {
				return Answer{}, errNoConversation
			}
			if th.Agent != "" && th.Agent != r.Agent {
				return Answer{}, fmt.Errorf("conversation belongs to another agent")
			}
		}
		if err := pay.Bind(r.Account, r.Agent, r.Session, r.On); err != nil {
			return Answer{}, err
		}
	}
	var chosen QueryOpts
	plat := Platform(r.Agent)
	if r.Agent != "" && plat == nil {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(r.Agent)), portablePrefix) {
			return Answer{}, fmt.Errorf("agent unavailable")
		}
		var err error
		chosen, err = AskAs(r.Account, r.Agent)
		if err != nil {
			return Answer{}, err
		}
	}

	// The conversation this belongs to, in the system of record. A client that
	// knows better says so — mail resolves a reply from its headers, which
	// beats "the last thing on this thread" when somebody answers a message
	// from last week.
	// The id shared by this conversation's first workflow record and the key
	// its thread is opened under, when this function is the thing that starts
	// it. Empty for a turn on a conversation that already exists.
	rootID := ""
	var th *thread.Thread
	switch {
	case r.On != "":
		// The caller is holding it. Scoped to the account by Get, so an id from
		// somewhere else is not a conversation.
		th = thread.Get(r.Account, r.On)
		if th == nil || th.Imported {
			return Answer{}, errNoConversation
		}
	default:
		if r.Ref != "" {
			th = thread.ByRef(r.Account, r.Ref)
		}
		if th == nil {
			// A client with no key of its own is starting a conversation, so
			// give it one.
			//
			// thread.Open returns nil for an empty key, and a nil thread means
			// every recording call below quietly does nothing: Said, SetAgent
			// and Answered all no-op on an empty id. So POST /agent/<name> —
			// which has no key until it has been told one — wrote nothing to
			// the record on a first call and returned no thread id, which is
			// the field its own documentation calls "returned always, because
			// a caller that wants a second turn needs it and has no other way
			// to learn it".
			//
			// Two things were broken by one missing string. A program could
			// never hold a conversation, so the door was a completion endpoint
			// wearing an agent's name; and the turn never reached
			// internal/thread, so an API conversation appeared in neither
			// /inbox nor /recall. "Written on every turn from every client" was
			// false for the one client that is a program.
			//
			// Minted here rather than in the door, because this is the surround
			// every client shares and the next client to arrive without a key
			// should not have to know this.
			// The key is the id the first turn's workflow record will carry.
			//
			// They were two separate mints, and the gap between them was a
			// conversation duplicated on every restart. adoptAll goes through
			// the flows looking for conversations the rail has not got yet,
			// and asks for a thread keyed by the root flow's id; a thread
			// opened under some other freshly-minted id is not that thread, so
			// it adopted the chain and made a second one. The web path never
			// had the bug because it keys on the flow id it already holds.
			//
			// One id for one conversation, then, and the two records can find
			// each other.
			key := r.Thread
			if strings.TrimSpace(key) == "" {
				key = newFlowID()
				rootID = key
			}
			th = thread.Open(r.Account, r.Client, key)
		}
	}
	if err := pay.Check(r.Account, r.Agent, r.Session, threadID(th)); err != nil {
		return Answer{}, err
	}
	// Who the conversation is with, so a surface that has an agent selected can
	// show that agent's conversations rather than all of them or none.
	thread.SetAgent(r.Account, threadID(th), r.Agent)
	// And who is on it. Writing puts you on a conversation by itself — see
	// thread.Add — so this is only for what a message cannot carry: the name
	// behind an address.
	if r.From != "" && strings.TrimSpace(r.FromName) != "" {
		thread.Join(r.Account, threadID(th), thread.Party{
			Kind: thread.RolePerson, Key: r.From, Name: strings.TrimSpace(r.FromName)})
	}

	opts := QueryOpts{
		PaidSession: r.Session,
		interactive: true,
		Context:     r.Context,
		Thread:      threadID(th),
		Public:      r.Public,
		History:     requestHistory(r.Account, threadID(th), r.MessageRef),
		Stream:      r.Stream,
	}
	if _, ok := group.FromScope(r.Account); ok {
		opts.GroupActor = r.From
	}
	if r.History != nil {
		opts.History = r.History
	}
	if !r.Public {
		opts.Extra = conversationReading(r.Account, threadID(th))
	}
	if r.Agent != "" && plat != nil {
		// Both halves. It took System only, so every one of this instance's
		// agents arrived at the chat and at agent+weather@ holding every tool
		// on the box — the allow-list that makes a specialist a specialist was
		// read on the Execute path and dropped on this one. See PlatformOpts,
		// which returns the pair for exactly this reason.
		o := PlatformOpts(plat)
		if o.anonymousTools {
			opts.Public, opts.anonymousTools, opts.Extra = true, true, ""
		}
		opts.System, opts.Tools, opts.NoTools, opts.Model = o.System, o.Tools, o.NoTools, o.Model
		// And what this agent knows about you, which is the thing that made
		// eleven agents worth having rather than one prompt eleven ways. The
		// scope was declared in the registry and read in one place — the
		// planner inside micro.Execute — so a conversation held here, or by
		// mail, never saw it. See notes.ForScopedContext.
		if plat.MemoryScope != "" && !r.Public && len(filterServices([]string{"notes"}, opts.Tools)) == 1 && !opts.NoTools {
			if mem := notes.ForScopedContext(r.Account, plat.MemoryScope); mem != "" {
				opts.System += "\n\nWhat you know about them:\n" + mem
			}
		}
	} else if r.Agent != "" {
		// Resolve before opening a conversation. A missing specialist must
		// never be replaced by the unrestricted default.
		opts.walletAgent = chosen.walletAgent
		opts.System, opts.Tools, opts.Model = chosen.System, chosen.Tools, chosen.Model
	}
	if strings.TrimSpace(r.System) != "" {
		opts.System = strings.TrimSpace(r.System) + "\n\n" + opts.System
		opts.System = strings.TrimSpace(opts.System)
	}

	Said(r.Account, threadID(th), r.Text, r.MessageRef, r.From)

	// The one category that is refused wherever it appears, before the model is
	// asked and before anything is charged.
	//
	// Only that category here. The full generation policy belongs where
	// somebody asks for something to be made — see service/images — because an
	// agent is handed text it did not choose: an arriving email, a fetched
	// page, a message from somebody else. Refusing to answer because that text
	// mentions something is how an inbox stops working.
	if reason, refused := safety.NeverAllowed(r.Text); refused {
		recordAnswer(r.Account, threadID(th), reason, "", r.As, r.AnswerRef)
		return Answer{Text: reason, Thread: threadID(th)}, nil
	}

	if th != nil && !r.Public && r.Client == thread.WebClient && len(r.Context.Messages) == 0 &&
		((th.Root && (r.Agent == "" || r.Agent == DefaultPlatformAgent) && strings.HasPrefix(r.Text, "/studio ")) ||
			(th.Agent == "studio" && r.Agent == "studio" && strings.HasPrefix(r.Text, "/micro "))) {
		text := studioHandoff(r)
		recordAnswer(r.Account, th.ID, text, "", r.As, r.AnswerRef)
		return Answer{Text: text, Thread: th.ID}, nil
	}

	// Personal notices are service records, never model instructions. Only
	// private web conversations can consult them here. Mail authenticates
	// its envelope separately and replies into the original mailbox.
	if !r.Public && r.Client == thread.WebClient && th != nil && r.Agent == modbot.ID {
		if text := privateNoticeAnswer(r.Account, th.ID, r.Text); text != "" {
			recordAnswer(r.Account, th.ID, text, "", r.As, r.AnswerRef)
			return Answer{Text: text, Thread: th.ID}, nil
		}
	}

	// Can this account afford an answer.
	//
	// Checked before the model is called, not after, because a refusal that
	// arrives having already spent the money is not a refusal. Answered so it
	// lands in the conversation like any other reply — somebody who asked a
	// question on their phone should read why nothing happened in the place
	// they asked, not find out by opening a wallet page.
	if reason, ok := affordable(r.Account); !ok {
		recordAnswer(r.Account, threadID(th), reason, "", r.As, r.AnswerRef)
		return Answer{Text: reason, Thread: threadID(th)}, nil
	}

	if !r.Public && checkinConversation(r.Account, threadID(th)) {
		// Only classify intent here: no tools, streamed prose or memory extraction.
		message, _ := json.Marshal(r.Text)
		intent, err := QueryWithOpts(r.Account, "Classify this check-in message: "+string(message), QueryOpts{NoTools: true, RawReply: true, History: opts.History, System: checkinReplyInstruction})
		if err != nil {
			return Answer{Thread: threadID(th)}, err
		}
		switch strings.TrimSpace(intent) {
		case "ACK":
			recordAnswer(r.Account, threadID(th), "ACK", "", r.As, r.AnswerRef)
			return Answer{Text: "ACK", Thread: threadID(th)}, nil
		case "REQUEST":
			// The ordinary agent handles an explicit request using the same thread.
		default:
			return Answer{Thread: threadID(th)}, fmt.Errorf("could not classify the check-in reply")
		}
	}

	// A presence check only confirms that this transport can reach Micro.
	if r.Agent == "" && (r.Client == thread.WhatsAppClient || r.Client == thread.SMSClient) && presenceCheck(r.Text) {
		const reply = "Yes, I’m here."
		recordAnswer(r.Account, threadID(th), reply, "", r.As, r.AnswerRef)
		return Answer{Text: reply, Thread: threadID(th)}, nil
	}

	via := r.Via
	via.Client, via.Thread = th.Client, th.Key
	id := rootID
	if id == "" {
		id = newFlowID()
	}
	if err := saveFlow(&Flow{ID: id, AccountID: r.Account, Agent: r.Agent,
		Source: r.Client, Trigger: r.Trigger, Prompt: r.Text, Via: via,
		ThreadID: threadID(th), Status: "running", CreatedAt: time.Now()}); err != nil {
		return Answer{Thread: threadID(th)}, err
	}
	opts.Stream = recordedProgress(id, opts.Stream)

	var items []result.Item
	opts.onResults = func(results []result.Item) {
		items = append([]result.Item(nil), results...)
	}
	var reviewed inboxTarget
	opts.reviewTarget = &reviewed
	answer, err := QueryWithOpts(r.Account, r.Text, opts)

	updateFlow(id, func(f *Flow) {
		if err == nil && reviewed.ID != "" {
			f.ReviewedInbox = &reviewed
		}
		f.Answer = answer
		if answer != "" {
			f.HTML = `<div class="card" id="agent-response">` + app.RenderString(answer) + `</div>`
		}
		f.Status = "done"
		if err != nil {
			f.Status, f.Error = "error", err.Error()
		}
		for i := range f.Steps {
			if f.Steps[i].Status == "running" {
				f.Steps[i].Status = f.Status
				f.Steps[i].Finished = time.Now().UTC()
			}
		}
	})

	answerRef := r.AnswerRef
	if err != nil {
		// Partial text is not a completed outcome after an interrupted run.
		answerRef = ""
	}
	recordAnswer(r.Account, threadID(th), answer, id, r.As, answerRef, items...)

	return Answer{Text: answer, Flow: id, Thread: threadID(th), Results: items}, err
}

// Opened is the conversation a message belongs to, started if it is new.
//
// Exported because a client that drives its own run still has to write to the
// record — the web streams, so it cannot hand the whole turn to Ask and wait.
// What it must not do is write its own version of the record, which is why
// these three are the only way in and Ask uses them too.
func Opened(account, client, key, ref, agentID string) string {
	id := ""
	if ref != "" {
		if th := thread.ByRef(account, ref); th != nil {
			id = th.ID
		}
	}
	if id == "" {
		id = threadID(thread.Open(account, client, key))
	}
	thread.SetAgent(account, id, agentID)
	return id
}

// Said records what a person wrote. It happens before the run, so a message
// that nothing answers is still in the record.
func Said(account, threadID, text, ref, from string) {
	SaidTo(account, threadID, text, ref, from, "")
}

// SaidTo is Said where the client also knows which of the account's addresses
// the message arrived at.
//
// A separate function rather than a sixth argument on Said, because Said has
// five callers across the clients and only mail has a "to" worth recording —
// a message in a shared room arrives at the room, not at one of your addresses.
func SaidTo(account, threadID, text, ref, from, to string) {
	if threadID == "" {
		return
	}
	thread.Add(thread.Message{
		Thread: threadID, Account: account, Role: thread.RolePerson,
		Text: text, Ref: ref, From: from, To: to,
	})
}

// Answered records what the agent replied, and which workflow produced it.
func Answered(account, threadID, text, workflow string, results ...result.Item) {
	AnsweredAs(account, threadID, text, workflow, "", results...)
}

// AnsweredAs is Answered, recording which address answered.
//
// Empty for every client but mail, where it is the address the reply goes out
// from — agent@, agent+news@, you+research@. It is the answer to "has *this*
// agent spoken on this conversation", which is not the same question as "has an
// agent spoken", and the difference only shows once two of them are on one
// thread: copy agent+news@ and agent+markets@ into the same mail and whichever
// ran first would otherwise silence the other, because the rule that keeps an
// agent from interrupting a conversation it has already joined would read the
// other agent's answer as its own.
func AnsweredAs(account, threadID, text, workflow, from string, results ...result.Item) {
	recordAnswer(account, threadID, text, workflow, from, "", results...)
}

func recordAnswer(account, threadID, text, workflow, from, ref string, results ...result.Item) {
	if threadID == "" || (strings.TrimSpace(text) == "" && len(results) == 0) {
		return
	}
	thread.Add(thread.Message{
		Thread: threadID, Account: account, Role: thread.RoleAgent,
		Text: text, Workflow: workflow, From: from, Ref: ref, Results: results,
	})
}

// AnsweredOnce records a recoverable reply using a stable delivery reference.
// Repeating it after a crash returns the existing message and waits for disk.
func AnsweredOnce(account, threadID, text, from, ref string) error {
	if ref == "" || thread.Add(thread.Message{
		Thread: threadID, Account: account, Role: thread.RoleAgent,
		Text: text, From: from, Ref: ref,
	}) == "" {
		return fmt.Errorf("could not record the answer in its source conversation")
	}
	return thread.Flush()
}

// History is a conversation's prior messages, as the model wants them.
func History(account, threadID string, max int) []QueryMessage {
	if threadID == "" || max <= 0 {
		return nil
	}
	msgs := thread.Messages(account, threadID, max)
	out := make([]QueryMessage, 0, len(msgs))
	for _, m := range msgs {
		role := "user"
		if m.Role == thread.RoleAgent {
			role = "assistant"
		}
		out = append(out, QueryMessage{Role: role, Text: m.Text})
	}
	return out
}

func threadID(th *thread.Thread) string {
	if th == nil {
		return ""
	}
	return th.ID
}

// An accepted queued message is already recorded; it is the new prompt, not
// another history turn. Exclude that exact client reference, not matching text.
func requestHistory(account, id, ref string) []QueryMessage {
	if ref == "" {
		return History(account, id, historyTurns)
	}
	var out []QueryMessage
	for _, m := range thread.Messages(account, id, historyTurns) {
		if m.Ref == ref {
			continue
		}
		role := "user"
		if m.Role == thread.RoleAgent {
			role = "assistant"
		}
		out = append(out, QueryMessage{Role: role, Text: m.Text})
	}
	return out
}

// Keep follow-ups on the decision the owner just selected. A reference is
// a hint only. PrivateReply rechecks ownership and the current revision.
func privateNoticeAnswer(account, id, text string) string {
	if _, shared := group.FromScope(account); shared {
		return ""
	}
	th := thread.Get(account, id)
	if th == nil || th.Client != thread.WebClient || th.Agent != modbot.ID {
		return ""
	}
	msgs := thread.Messages(account, id, 6)
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role != thread.RoleAgent {
			continue
		}
		previous := msgs[i].Text
		if strings.HasPrefix(previous, "Your ") && !strings.ContainsAny(text, "0123456789") {
			if _, rest, ok := strings.Cut(previous, " (reference "); ok {
				if ref, _, ok := strings.Cut(rest, ")"); ok {
					return modbot.PrivateReply(account, text+" "+ref, "")
				}
			}
		}
		if strings.HasPrefix(previous, "Which item do you mean?") {
			return modbot.PrivateReply(account, text, "")
		}
		break
	}
	if modbot.AboutNotice(text) {
		return modbot.PrivateReply(account, text, "")
	}
	return ""
}

func presenceCheck(text string) bool {
	switch strings.TrimRight(strings.ToLower(strings.TrimSpace(text)), "?.!") {
	case "you there", "are you there":
		return true
	}
	return false
}
