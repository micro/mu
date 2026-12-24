// Package thread is the system of record: what was said, to whom, on which
// conversation.
//
// Everything in Mu that a person does is a message. An email, a Discord DM, a
// WhatsApp reply, a line typed on the web, an answer an agent sent back. The
// clients differ in protocol and in nothing else, so the record of what passed
// through them is one thing, and this is it.
//
// # Why this is not a service
//
// A service is something a caller may choose to use. A system of record is not
// a choice: it is written on every turn, from every client, whether or not
// anybody asks. Making it a service would put the core of the product behind a
// decision an agent takes — and an agent that forgot to call it would simply
// stop remembering.
//
// So the writing lives here, in the substrate, alongside the others that are
// nobody's choice: internal/quota decides what things cost, internal/x402
// prices a request, internal/auth says who you are. None of them is a service
// and none of them should be.
//
// Reading is a different question, and a service over this one is welcome —
// `threads_search` is a perfectly good tool, because searching your own past is
// something an agent decides to do. The test for whether that has been built in
// the right place: delete the service and nothing breaks. Clients still record,
// the agent still gets its history, the pages still render. You lose only the
// ability to go looking on purpose.
//
// # Messages, not events
//
// A message is what somebody said. An event is anything that happened, and a
// log that accepts anything has no schema and cannot be queried a year later.
// There are already two event-shaped things here — service/stream is the
// instance's public timeline and internal/usage is the counters — and a third
// would be the fourth message-shaped thing in a catalogue that is meant to be
// readable. If a second kind of event ever needs this treatment, a message
// becomes a kind of event and the store does not change.
//
// # This is not a workflow
//
// agent.Flow is a workflow record: the steps a task took, the tools it called,
// how long it ran. That is how an answer was produced. This is what was said.
// They were one struct for a while, which is how a workflow record ended up
// standing in as conversation history, and they have different lifetimes: a
// workflow record is debugging and can expire, a message is memory and should
// not.
package thread

import (
	"crypto/rand"
	"encoding/hex"
	"mu/internal/result"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"mu/internal/data"
)

// Role is who wrote a message. Two values and no more: a message is from the
// person or from the thing answering them.
const (
	RolePerson = "person"
	RoleAgent  = "agent"
)

// Thread is one conversation on one client.
//
// Identified by the client and that client's own key for it — a channel id, a
// phone number, the first message id of a mail chain. Opaque here: only the
// client knows what a conversation is on its own service, and this stores
// whatever it says without interpreting it.
type Thread struct {
	Saved bool `json:"saved,omitempty"`
	// Root identifies the account's continuing web conversation. It is
	// independent of which conversation was most recently visited.
	Root bool `json:"root,omitempty"`
	// Imported marks a transcript restored from an account archive. Its
	// provider identifiers remain useful provenance, but must not reconnect
	// the history to new live traffic.
	Imported  bool       `json:"imported,omitempty"`
	Canonical string     `json:"canonical,omitempty"` // Legacy identity of a merged conversation.
	Handled   time.Time  `json:"handled,omitempty"`
	Evidence  []Evidence `json:"-"`
	ID        string     `json:"id"`
	Account   string     `json:"account"`
	Client    string     `json:"client"`
	Key       string     `json:"key"`
	Subject   string     `json:"subject,omitempty"`
	// Attachment is an opaque reference supplied by the client. The client
	// resolves its contents afresh; the record holds neither generated context
	// nor source text attributed to the person who attached it.
	Attachment string `json:"attachment,omitempty"`
	// Agent is who the conversation is with — one of the account's own, by id,
	// or empty for the default. A conversation is with somebody, and without
	// this a page that has an agent selected has to either show every
	// conversation on the account or none: both were tried and both read as the
	// surface having lost track of which agent you were talking to.
	Agent string `json:"agent,omitempty"`
	// Parties is everybody on this conversation: the account it belongs to, the
	// agent answering, and anybody else who has written in or been added.
	//
	// A conversation had exactly two sides — an owner and an agent — which is
	// true of a chat on a page and of nothing else. Mail already breaks it: a
	// stranger writes to agent@, the agent answers, and the owner is a third
	// party who can read it and was never in the exchange. A group is four
	// people and an agent. An agent writing to another agent is two agents and
	// nobody.
	//
	// This records who is on a conversation. It does not yet decide who may read
	// one — Get, Messages and Search are still scoped to Account, so being a
	// party to somebody else's thread grants nothing. Widening that is a
	// separate decision and a deliberate one; recording it first is what makes
	// the decision possible.
	Parties []Party   `json:"parties,omitempty"`
	Started time.Time `json:"started"`
	Updated time.Time `json:"updated"`
	// Held means this arrived from somebody the account has never heard of and
	// has not been let in. It is in the record and visible, and nothing acts on
	// it until it is released. See gate.go.
	Held bool `json:"held,omitempty"`
	// Seen is when the owner last looked at this conversation. Anything that
	// happened after it is unread.
	//
	// A timestamp rather than a flag, because "unread" is a comparison and a
	// flag is a copy of one — two writers and the flag drifts from the thing it
	// describes. This is also why marking a conversation unread again is one
	// assignment rather than a second piece of state.
	Seen time.Time `json:"seen,omitempty"`
	// Visited records navigation independently of read/unread state.
	Visited time.Time `json:"visited,omitempty"`
}

// Party is somebody on a conversation.
//
// Identified by a key rather than by an account, because most of them are not
// accounts here: a stranger who emailed in is an address, a Discord user is an
// id on somebody else's service. Key is whatever the client used to name them,
// and it is what a message's From matches.
type Party struct {
	// Kind is RolePerson or RoleAgent. The same two words a message uses,
	// because they answer the same question about a different noun.
	Kind string `json:"kind"`
	// Key is how this party is addressed on the client the conversation is on:
	// an email address, a phone number, a channel-scoped user id. Empty means
	// the account the conversation belongs to, which is how every message
	// written before this existed identifies its author.
	Key string `json:"key,omitempty"`
	// Name is what to call them, when the client knew. Falls back to Key.
	Name string `json:"name,omitempty"`
	// Agent is which agent, for a party of RoleAgent: one of the account's own
	// by id, or empty for the default.
	Agent  string    `json:"agent,omitempty"`
	Joined time.Time `json:"joined"`
}

// Message is one thing said.
type Message struct {
	SourceHTML string        `json:"source_html,omitempty"`
	Source     *Source       `json:"source,omitempty"`
	Results    []result.Item `json:"results,omitempty"`
	ID         string        `json:"id"`
	Thread     string        `json:"thread"`
	Account    string        `json:"account"`
	Role       string        `json:"role"`
	Text       string        `json:"text"`
	At         time.Time     `json:"at"`
	// Ref is the client's own identifier for this message, where it has one —
	// a mail Message-ID. It is how a reply finds the conversation it continues
	// when the client knows better than the store does: answering something
	// from last week is answering *that*, not whatever has happened since.
	Ref string `json:"ref,omitempty"`
	// Workflow is the run that produced this message, when an agent wrote it.
	// A pointer rather than the steps themselves, because how an answer was
	// produced is a different question with a different lifetime.
	Workflow string `json:"workflow,omitempty"`
	// From is who wrote it, where that is not simply the account — somebody
	// else's address, on mail that was answered on the owner's behalf.
	From string `json:"from,omitempty"`
	// To is the address it arrived at, where the client knows one.
	//
	// The fact that explains why a message is in this inbox at all. An account
	// has several addresses — you@, you+research@, agent@ — and which one was
	// written to decides whether the agent woke, which agent woke, and which
	// mailbox the conversation belongs in. None of that was recorded, so a
	// conversation could be read in full without ever saying who it was sent
	// to, and the page had nothing to show because nothing had been stored.
	To string `json:"to,omitempty"`
}

// Conversation history is retained until explicitly deleted. Model context
// limits live in agent/memory.go and must never evict stored conversations.

// One lock over everything, and an index so that everything is not what gets
// walked.
//
// The lock is shared by every account, which is fine while the work under it is
// bounded and was not: List, Search, ByRef, findUnlocked each walked
// every thread on the instance to answer a question about one account. On a
// single-user instance that is invisible. On a busy one it is the whole store
// scanned to draw one sidebar, with every writer queued behind it.
//
// owned is that index. It costs a map entry per thread and removes the scans;
// sharding the lock itself can wait until the scans are gone and it is still
// slow, because a lock split before the work under it shrinks is a lock split
// twice.
var (
	mu       sync.RWMutex
	threads  = map[string]*Thread{}            // id → thread
	messages = map[string][]*Message{}         // thread id → messages, oldest first
	owned    = map[string]map[string]*Thread{} // account → id → thread
	held     = map[string]int{}                // account → message count
)

// The record follows $HOME, and is read the first time somebody asks for it.
//
// This was read in init(), which sounds harmless and was not. init runs before
// anything can set HOME, so the record a process worked on was whichever one
// existed at the instant the binary started, for the whole of its life. A test
// that points HOME at a fresh directory — every test in this repo that touches
// a conversation does — got the real store regardless: it read the machine's
// actual conversations, added its fixtures to them, and the flusher wrote the
// result back to disk a second later.
//
// The live store on the machine this was found on held 38 threads. One was a
// person's. The other 37 were fixtures called bridge_reader, held_reader,
// mailbox_unread and so on, deposited by `go test` over weeks.
//
// It also produced a bug that read as a product bug: the IMAP bridge returning
// every message twice. It was not the bridge. The bridge test had run before,
// left its two messages in the real store under the account name it uses, and
// on the next run found its own leavings sitting beside the two it had just
// written. Nothing in the failure pointed at HOME, and nothing could: the test
// sets HOME correctly, and the code reads it correctly — a hundred milliseconds
// too early.
//
// So: load on first use, from the HOME in effect then, and load again if HOME
// changes under us. Flush writes back only to the home it read from, so a flush
// that falls due after a test has restored HOME cannot spill fixtures into the
// real one.
var (
	loaded     bool   // the record has been read
	loadedFrom string // the $HOME it was read from
	flushOnce  sync.Once
)

// Load warms the local view during server startup, before pages are served.
func Load() { ensure() }

func ensure() {
	home := os.Getenv("HOME")

	mu.RLock()
	ours := loaded && loadedFrom == home
	mu.RUnlock()
	if ours {
		return
	}

	mu.Lock()
	defer mu.Unlock()
	if loaded && loadedFrom == home {
		return
	}

	// A different home is a different record. Anything unflushed belonged to
	// the old one and goes with it.
	threads = map[string]*Thread{}
	messages = map[string][]*Message{}
	owned = map[string]map[string]*Thread{}
	held = map[string]int{}
	dirty.Store(false)
	loaded, loadedFrom = true, home

	var stored struct {
		Threads  []*Thread  `json:"threads"`
		Messages []*Message `json:"messages"`
	}
	if err := data.LoadJSON("threads.json", &stored); err == nil {
		for _, t := range stored.Threads {
			threads[t.ID] = t
			ownUnlocked(t)
		}
		for _, m := range stored.Messages {
			messages[m.Thread] = append(messages[m.Thread], m)
			held[m.Account]++
		}
		for id := range messages {
			sortByTime(messages[id])
			if t := threads[id]; t != nil {
				for _, m := range messages[id] {
					if m.Account == t.Account && m.At.After(t.Updated) {
						t.Updated = m.At
					}
				}
			}
		}
	}

	flushOnce.Do(func() { go flusher() })
}

// ownUnlocked files a thread under its account. Caller holds mu.
func ownUnlocked(t *Thread) {
	if owned[t.Account] == nil {
		owned[t.Account] = map[string]*Thread{}
	}
	owned[t.Account][t.ID] = t
}

// dropUnlocked removes a thread from every index. Caller holds mu.
func dropUnlocked(t *Thread) {
	held[t.Account] -= len(messages[t.ID])
	if held[t.Account] < 0 {
		held[t.Account] = 0
	}
	delete(messages, t.ID)
	delete(threads, t.ID)
	if m := owned[t.Account]; m != nil {
		delete(m, t.ID)
		if len(m) == 0 {
			delete(owned, t.Account)
		}
	}
}

// Open finds the conversation a client is on, or starts one.
//
// Scoped to the account as well as the client, because a thread key is a string
// somebody else's service chose — a phone number is not a secret, and two
// accounts may well be handed the same channel id.
func Open(account, client, key string) *Thread {
	return OpenAt(account, client, key, time.Now().UTC())
}

// OpenAt preserves source timestamps when rebuilding an incoming-message index.
func OpenAt(account, client, key string, at time.Time) *Thread {
	ensure()
	if account == "" || client == "" || key == "" {
		return nil
	}
	mu.Lock()
	defer mu.Unlock()

	if t := findUnlocked(account, client, key); t != nil {
		return t
	}
	if at.IsZero() {
		at = time.Now().UTC()
	}
	now := at
	t := &Thread{ID: newID(), Account: account, Client: client, Key: key,
		Started: now, Updated: now}
	threads[t.ID] = t
	ownUnlocked(t)
	save()
	return t
}

// Root returns the account's continuing web conversation, creating it once
// when needed. The store lock makes first access safe across concurrent opens.
func Root(account string) *Thread {
	ensure()
	if account == "" {
		return nil
	}
	mu.Lock()
	defer mu.Unlock()

	var root *Thread
	dirtyRoot := false
	for _, t := range owned[account] {
		if !t.Root {
			continue
		}
		if t.Imported || t.Client != WebClient || t.Agent != "" || t.Canonical != "" {
			t.Root = false
			dirtyRoot = true
			continue
		}
		if root == nil {
			root = t
			continue
		}
		if t.ID < root.ID {
			root.Root = false
			root = t
			dirtyRoot = true
		} else {
			t.Root = false
			dirtyRoot = true
		}
	}
	if root != nil {
		if dirtyRoot {
			save()
		}
		return root
	}

	now := time.Now().UTC()
	root = &Thread{ID: newID(), Account: account, Client: WebClient, Key: "root",
		Root: true, Started: now, Updated: now}
	threads[root.ID] = root
	ownUnlocked(root)
	save()
	return root
}

// Find returns an existing conversation, or nil.
func Find(account, client, key string) *Thread {
	ensure()
	mu.RLock()
	defer mu.RUnlock()
	return findUnlocked(account, client, key)
}

func findUnlocked(account, client, key string) *Thread {
	for _, t := range owned[account] {
		if !t.Imported && t.Client == client && t.Key == key {
			if current := resolveUnlocked(account, t.ID); current != nil {
				return current
			}
		}
	}
	return nil
}

// Get returns a conversation by id, scoped to its owner.
func Get(account, id string) *Thread {
	ensure()
	mu.RLock()
	defer mu.RUnlock()
	return resolveUnlocked(account, id)
}

// ByRef finds the conversation containing a message the client named.
//
// Mail's use: a reply carries In-Reply-To and References, and any of those ids
// may be one we recorded. Scoped to the account, because a message id is a
// string somebody else's mail server wrote — unscoped, quoting one would attach
// a stranger to somebody else's conversation and hand over its history.
func ByRef(account string, refs ...string) *Thread {
	ensure()
	want := map[string]bool{}
	for _, r := range refs {
		for _, id := range Refs(r) {
			want[id] = true
		}
	}
	if len(want) == 0 {
		return nil
	}

	mu.RLock()
	defer mu.RUnlock()

	// Newest first, so a long chain continues from its head rather than its
	// middle: a client quotes every id in the thread, and matching the oldest
	// would fan the conversation into a bush.
	var best *Message
	for id := range owned[account] {
		if t := threads[id]; t == nil || t.Imported {
			continue
		}
		for _, m := range messages[id] {
			if m.Ref == "" || !want[m.Ref] {
				continue
			}
			if best == nil || m.At.After(best.At) {
				best = m
			}
		}
	}
	if best == nil {
		return nil
	}
	return threads[best.Thread]
}

// Refs pulls <...> bracketed ids out of a header value, which is the form mail
// uses. A value with no brackets is one id.
func Refs(s string) []string {
	var out []string
	rest := s
	for {
		start := strings.Index(rest, "<")
		if start < 0 {
			break
		}
		end := strings.Index(rest[start:], ">")
		if end < 0 {
			break
		}
		out = append(out, rest[start:start+end+1])
		rest = rest[start+end+1:]
	}
	if len(out) == 0 {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// Add records something said, and returns its id.
//
// Recording the same message twice records it once. Ref is the client's own
// identifier — a mail Message-ID — so two callers who both saw the same arrival
// are describing one event, and the second is answered with the first's id
// rather than a second line in the conversation. Mail has two such callers on
// purpose: one writes down that a message was delivered, the other runs the
// agent that answers it, and neither can be made to depend on the other having
// gone first. Only Ref carries this — a message with none is only ever recorded
// by whoever saw it.
func Add(m Message) string {
	ensure()
	if m.Thread == "" || m.Account == "" || strings.TrimSpace(m.Text) == "" {
		return ""
	}
	mu.Lock()
	defer mu.Unlock()

	t := resolveUnlocked(m.Account, m.Thread)
	if t == nil || t.Account != m.Account || t.Imported {
		return ""
	}
	m.Thread = t.ID
	if m.Ref != "" {
		for _, have := range messages[m.Thread] {
			if have.Ref == m.Ref {
				if m.Source != nil {
					have.Source = m.Source
					have.Text = m.Text
					have.SourceHTML = m.SourceHTML
					save()
				}
				return have.ID
			}
		}
	}
	if m.ID == "" {
		m.ID = newID()
	}
	if m.At.IsZero() {
		m.At = time.Now().UTC()
	}
	if m.Role == "" {
		m.Role = RolePerson
	}
	stored := m
	messages[m.Thread] = append(messages[m.Thread], &stored)
	held[m.Account]++
	if stored.At.After(t.Updated) {
		t.Updated = stored.At
	}
	// Imported older messages must not move a conversation down the inbox,
	// or become its apparent newest message until the next restart.
	if len(messages[m.Thread]) > 1 && stored.At.Before(messages[m.Thread][len(messages[m.Thread])-2].At) {
		sortByTime(messages[m.Thread])
	}
	// What the conversation is about, from whatever opened it.
	//
	// This took the subject from a person's message only, so a conversation the
	// agent starts had none — and the daily briefing, which is exactly that,
	// arrived in the inbox as "Untitled". A conversation is named by its first
	// message whoever wrote it.
	if t.Subject == "" {
		t.Subject = summarise(stored.Text)
	}
	// Whoever spoke is on the conversation. Parties accrete from what actually
	// happened rather than needing a client to declare them, which means the
	// mail thread where a stranger wrote in has both of them on it without mail
	// knowing this exists.
	joinUnlocked(t, Party{Kind: stored.Role, Key: stored.From, Agent: t.Agent, Joined: stored.At})
	// Your own words are read the moment you write them. Everything else —
	// somebody writing in, an agent answering, a briefing arriving — is not, and
	// that is the whole of the unread rule.
	//
	// A person's message with no From is the owner; one with a From is somebody
	// else writing to an address they own, which is exactly the case a mailbox
	// exists for.
	if stored.Role == RolePerson && stored.From == "" {
		if stored.At.After(t.Seen) {
			t.Seen = stored.At
		}
		if t.Client == WebClient && stored.At.After(t.Visited) {
			t.Visited = stored.At
		}
	}
	save()
	return stored.ID
}

// Join puts somebody on a conversation who has not written to it.
//
// Everything else here records what happened; this records who is expected to.
// A shared inbox is exactly the case that cannot be derived from messages — the
// colleague who has been added and has not said anything yet is still supposed
// to see it.
func Join(account, id string, p Party) {
	ensure()
	mu.Lock()
	defer mu.Unlock()
	t := resolveUnlocked(account, id)
	if t == nil || t.Account != account {
		return
	}
	if joinUnlocked(t, p) {
		save()
	}
}

// joinUnlocked adds a party if it is not already there. Caller holds mu.
//
// Matched on kind and key together: the owner writing and the agent answering
// are two parties with the same empty key, which is the common case and would
// otherwise collapse into one.
func joinUnlocked(t *Thread, p Party) bool {
	if p.Kind == "" {
		p.Kind = RolePerson
	}
	for i, have := range t.Parties {
		if have.Kind != p.Kind || have.Key != p.Key {
			continue
		}
		// Something learned late — a name the first message did not carry.
		if have.Name == "" && p.Name != "" {
			t.Parties[i].Name = p.Name
			return true
		}
		return false
	}
	if p.Joined.IsZero() {
		p.Joined = time.Now().UTC()
	}
	t.Parties = append(t.Parties, p)
	return true
}

// Parties is who is on a conversation, scoped to its owner.
func Parties(account, id string) []Party {
	ensure()
	mu.RLock()
	defer mu.RUnlock()
	t := resolveUnlocked(account, id)
	if t == nil || t.Account != account {
		return nil
	}
	return append([]Party(nil), t.Parties...)
}

// Messages returns a conversation's messages, oldest first. limit 0 is all of
// them; a positive limit returns the most recent that many, still in order.
func Messages(account, threadID string, limit int) []Message {
	ensure()
	mu.RLock()
	defer mu.RUnlock()

	t := resolveUnlocked(account, threadID)
	if t == nil || t.Account != account {
		return nil
	}
	src := messages[t.ID]
	if limit > 0 && len(src) > limit {
		src = src[len(src)-limit:]
	}
	out := make([]Message, 0, len(src))
	for _, m := range src {
		out = append(out, *m)
	}
	return out
}

// MessageWindow reads a bounded page from the end of an owned conversation.
// It copies only the returned messages, even for a long-running dialogue.
func MessageWindow(account, threadID string, before, limit int) ([]Message, bool) {
	ensure()
	mu.RLock()
	defer mu.RUnlock()
	t := resolveUnlocked(account, threadID)
	if t == nil || t.Account != account {
		return nil, false
	}
	src := messages[t.ID]
	if before < 0 {
		before = 0
	}
	if before > len(src) {
		before = len(src)
	}
	if limit <= 0 || limit > 100 {
		limit = 100
	}
	end := len(src) - before
	start := end - limit
	if start < 0 {
		start = 0
	}
	out := make([]Message, 0, end-start)
	for _, m := range src[start:end] {
		out = append(out, *m)
	}
	return out, start > 0
}

// List returns an account's conversations, most recently active first.
func List(account string, limit int) []Thread {
	ensure()
	mu.RLock()
	defer mu.RUnlock()

	var out []Thread
	for _, t := range owned[account] {
		// Held conversations are not in the list, which is the whole point of
		// the state: somebody nobody here has heard of cannot put a line in
		// front of you until you or an agent lets them. See HeldFor.
		if t.Held || t.Canonical != "" {
			continue
		}
		out = append(out, *t)
	}
	sortByUpdated(out)
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// ExportThread is one complete account-owned conversation. Unlike List it
// includes held and canonical projection threads: an account export is an
// inventory, not a navigation view.
type ExportThread struct {
	Thread   Thread    `json:"thread"`
	Messages []Message `json:"messages"`
}

// Export returns every conversation owned by account with its full retained
// message history. Copies are made while the store lock is held so the archive
// cannot observe a thread from one moment and its messages from another.
func Export(account string) []ExportThread {
	ensure()
	mu.RLock()
	defer mu.RUnlock()
	result := make([]ExportThread, 0, len(owned[account]))
	for _, current := range owned[account] {
		item := ExportThread{Thread: *current}
		item.Thread.Parties = append([]Party(nil), current.Parties...)
		for _, message := range messages[current.ID] {
			item.Messages = append(item.Messages, *message)
		}
		result = append(result, item)
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].Thread.ID < result[j].Thread.ID
	})
	return result
}

// sortByUpdated is newest first, which every list of these is.
func sortByUpdated(out []Thread) {
	sort.Slice(out, func(i, j int) bool {
		if out[i].Updated.Equal(out[j].Updated) {
			if out[i].Started.Equal(out[j].Started) {
				return out[i].ID > out[j].ID
			}
			return out[i].Started.After(out[j].Started)
		}
		return out[i].Updated.After(out[j].Updated)
	})
}

// save marks the store dirty. Caller holds mu.
//
// It used to marshal every message on this instance and fsync the file, while
// holding the write lock, on every single message — so the whole record was
// rewritten twice per turn of every conversation, and every reader waited
// behind it. Adoption made that visible: it writes a message at a time, so
// carrying a few hundred old conversations across meant a few hundred full-file
// writes with the lock held, and the UI stopped answering.
//
// Now a write is a flag. The flusher below does the work, at most once a second,
// with the lock released while it marshals and writes. The cost is that a crash
// can lose the last second of conversation; the alternative was freezing the
// product to avoid it.
func save() { dirty.Store(true) }

var (
	dirty   atomic.Bool
	writeMu sync.Mutex // one writer at a time, held only around the write
)

// flushInterval bounds how stale the file on disk can be.
const flushInterval = time.Second

func flusher() {
	for range time.Tick(flushInterval) {
		Flush()
	}
}

// Flush writes the store out now, if anything changed.
//
// Exported for the two callers that cannot wait for the tick: a test that wants
// to know the file is on disk, and anything shutting down.
func Flush() error {
	// Serialize the dirty check, snapshot and write, not just the write. A
	// caller awaiting durability must wait for an in-flight flush, and older
	// snapshots must never overwrite newer ones.
	writeMu.Lock()
	defer writeMu.Unlock()
	// Only back to the home it was read from. A tick that falls due after a
	// test has restored HOME would otherwise write that test's fixtures into
	// the real store, which is how 37 of them got there.
	mu.RLock()
	ours := loaded && loadedFrom == os.Getenv("HOME")
	mu.RUnlock()
	if !ours {
		return nil
	}
	if !dirty.Swap(false) {
		return nil
	}
	var stored struct {
		Threads  []Thread  `json:"threads"`
		Messages []Message `json:"messages"`
	}
	// Values, not pointers, and copied under the read lock.
	//
	// This took the pointers and marshalled them after releasing the lock, which
	// reads every field of every struct while Add is writing to them — a data
	// race, and the kind that corrupts the file it is writing rather than
	// crashing where you can see it. A test holds it now.
	//
	// The copy is the price of marshalling outside the lock, and marshalling
	// outside the lock is the point: the whole record is serialised here, and
	// doing that with writers queued behind it is what makes a page hang.
	mu.RLock()
	stored.Threads = make([]Thread, 0, len(threads))
	stored.Messages = make([]Message, 0, len(threads)*4)
	for _, t := range threads {
		stored.Threads = append(stored.Threads, *t)
	}
	for _, msgs := range messages {
		for _, m := range msgs {
			stored.Messages = append(stored.Messages, *m)
		}
	}
	mu.RUnlock()

	if err := data.SaveJSON("threads.json", stored); err != nil {
		dirty.Store(true)
		return err
	}
	return nil
}

func sortByTime(m []*Message) {
	sort.Slice(m, func(i, j int) bool { return m[i].At.Before(m[j].At) })
}

// summarise makes a one-line name for a conversation from its first message.
// summarise makes a one-line name for a conversation from its first message.
//
// The first line, where there is one worth having. A message that arrived by
// mail is its subject, a blank line, then the body — and flattening all of that
// into one string produced "Invoice 4021 Attached is this month\u2019s invoice for"
// where the subject was sitting right there on line one. Same for the briefing,
// whose first line is its title.
//
// Falls back to the flattened whole for a message that opens with a long
// paragraph, which is what somebody typing into a chat box writes.
func summarise(text string) string {
	if line, _, ok := strings.Cut(strings.TrimSpace(text), "\n"); ok {
		if line = strings.TrimSpace(line); line != "" && len(line) <= 80 {
			return line
		}
	}
	text = strings.TrimSpace(strings.ReplaceAll(text, "\n", " "))
	for strings.Contains(text, "  ") {
		text = strings.ReplaceAll(text, "  ", " ")
	}
	if len(text) > 80 {
		text = strings.TrimSpace(text[:80]) + "…"
	}
	return text
}

func newID() string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return hex.EncodeToString([]byte(time.Now().UTC().Format(time.RFC3339Nano)))
	}
	return hex.EncodeToString(b)
}

// SetAgent records who a conversation is with.
//
// Set on every turn rather than at Open, because Open is also how an existing
// conversation is found and the answer can change: writing to agent+news@ after
// a week of writing to agent@ is a conversation with news from that point on.
// The last agent to answer is the one the conversation is with.
func SetAgent(account, id, agentID string) {
	ensure()
	mu.Lock()
	defer mu.Unlock()
	t := resolveUnlocked(account, id)
	if t == nil || t.Account != account || t.Agent == agentID {
		return
	}
	t.Agent = agentID
	save()
}

// Name says what a conversation is about, when the client knows better than the
// first line of its first message does.
//
// Mail knows: a message has a Subject header, and it is not part of what the
// person wrote. Without this the only way to give a conversation a subject was
// to prepend it to the body of the first message — which is exactly what the
// mail paths did, so every message on a mail thread opened with the subject and
// a reader saw it once as the heading and again at the top of every message.
//
// First one wins, like the derived subject it replaces: a thread is named by
// how it started, and "Re: Re: Lunch" arriving on message nine is not a rename.
func Name(account, id, subject string) {
	ensure()
	subject = strings.TrimSpace(subject)
	if subject == "" {
		return
	}
	mu.Lock()
	defer mu.Unlock()
	t := resolveUnlocked(account, id)
	if t == nil || t.Account != account || t.Subject != "" {
		return
	}
	t.Subject = subject
	save()
}

// Delete removes a conversation and everything said on it.
//
// The record is memory and trimming it is forgetting, which is why nothing
// expires it — but it is somebody's own memory, and being unable to delete a
// conversation from your own account is not a durability guarantee, it is a
// missing button.
//
// Silent about whether there was one: every caller is a person clicking Delete,
// and "there was nothing there" and "it is gone now" are the same outcome to
// them.
func Delete(account, id string) {
	ensure()
	mu.Lock()
	t := resolveUnlocked(account, id)
	if t == nil || t.Account != account {
		mu.Unlock()
		return
	}
	gone := []Thread{*t}
	for _, old := range owned[account] {
		if old.ID != t.ID && resolveUnlocked(account, old.ID) == t {
			gone = append(gone, *old)
		}
	}
	for _, old := range gone {
		dropUnlocked(&old)
	}
	save()
	mu.Unlock()

	for _, old := range gone {
		forget(old)
	}
}

// Deleted is told when a conversation is removed, so whatever else was written
// down about it goes too.
//
// A hook because this store is underneath the product and the things holding
// the other half of a conversation are not: agent/ keeps a workflow record per
// run, and a run belongs to the conversation it was part of.
//
// Not an optional tidy-up. Deleting a conversation and leaving its runs behind
// is not "the two records have different lifetimes", it is orphaned data that a
// start-up migration then reads and uses to put the conversation back. See
// agent.ForgetConversation.
var Deleted func(t Thread)

// forget runs the hook outside the lock, because what it calls will want to
// read this store.
func forget(t Thread) {
	if Deleted != nil {
		Deleted(t)
	}
}

// Forget removes an account's whole record: every conversation, everything said
// on any of them.
//
// For account deletion, which had no way to reach this store — the record is
// written by the machinery rather than by a service, so nothing owned it and
// nothing cleared it. Deleting your account left the transcript of every
// conversation you had ever had on disk, which is the worst possible thing to
// forget to delete.
func Forget(account string) {
	ensure()
	if account == "" {
		return
	}
	mu.Lock()
	gone := make([]Thread, 0, len(owned[account]))
	for _, t := range owned[account] {
		gone = append(gone, *t)
		dropUnlocked(t)
	}
	delete(owned, account)
	delete(held, account)
	save()
	mu.Unlock()

	// Everything written down about every one of them, for the same reason
	// this function exists: deleting an account that leaves the runs behind
	// has not deleted the transcript, it has moved it.
	for _, t := range gone {
		forget(t)
	}
}

// SetRef records the client's identifier for a message after the fact.
//
// An outbound id does not exist until the message has actually been sent, and
// the message is written down before that — a reply that fails to send still
// has to be in the record. Without this the answer to an answer would not find
// the conversation it belongs to.
func SetRef(account, messageID, ref string) {
	ensure()
	if ref = strings.TrimSpace(ref); ref == "" {
		return
	}
	mu.Lock()
	defer mu.Unlock()
	for id := range owned[account] {
		for _, m := range messages[id] {
			if m.ID == messageID {
				m.Ref = ref
				save()
				return
			}
		}
	}
}

// WebClient names the web page in the record, so a conversation there can be
// told from one by mail. A client that owns its own door declares its own name
// beside it — see mail.Client; these are here because more than one package has
// to say the same word and none of them owns it.
const WebClient = "web"

// ChatClient names a conversation that happened in a room or over XMPP.
//
// Two packages write it and neither may import the other: service/chat records
// a person-to-person XMPP exchange (xmpp_record.go) and agent/chat records the
// agent answering in a room. A service may not import an agent, so a constant
// owned by either would have to be copied into the other — and a copy that
// drifted would file the two halves of one conversation under two clients.
const ChatClient = "chat"

// SMSClient names a conversation that happened over a phone number.
//
// Here for the same reason ChatClient is: service/sms records what arrives and
// agent/sms records the answer, a service may not import an agent, and a
// constant copied into both is one that drifts and files the two halves of one
// conversation under two clients.
const SMSClient = "sms"

// WhatsAppClient names a conversation that happened over WhatsApp.
//
// Its own client rather than SMSClient with a flag, because the reply has to go
// back the same way: a WhatsApp conversation answered by text arrives on the
// other person's phone as a second thread, from a number they do not recognise,
// and nothing about the message would say why. What the record is for is
// knowing which door somebody came through.
const WhatsAppClient = "whatsapp"

// Rename moves a whole account's record to a new id.
//
// An account id is the key of `owned`, the Account on every Thread and on every
// Message, so renaming one is a rename in three places at once — which is why
// this is here rather than assembled at a call site out of the exported parts.
//
// It exists for claiming: somebody writes to agent@ from an address nobody
// knows, gets an answer, and later signs up and picks a username. The account is
// renamed rather than replaced so the conversation they already had is the one
// they find when they log in — see auth.Claim. Copying instead would leave the
// record behind, which is the only thing that made an unclaimed account worth
// having.
func Rename(oldID, newID string) {
	ensure()
	if oldID == "" || newID == "" || oldID == newID {
		return
	}
	mu.Lock()
	defer mu.Unlock()

	ts, ok := owned[oldID]
	if !ok {
		return
	}
	// Nothing is merged. A new id that is somehow already in use would join two
	// people's conversations, which is worse than the rename not happening.
	//
	// Whether it *holds* anything, not whether the key is there: an empty map
	// under a name is what reading somebody's empty record leaves behind, and
	// refusing on that would block a rename over nothing at all.
	if existing, taken := owned[newID]; taken && len(existing) > 0 {
		return
	}

	for id, t := range ts {
		t.Account = newID
		for _, m := range messages[id] {
			m.Account = newID
		}
	}
	owned[newID] = ts
	delete(owned, oldID)
	held[newID] = held[oldID]
	delete(held, oldID)
	save()
}

// SetAttachment records the reference accompanying a conversation. Ownership
// is checked exactly as for the conversation itself.
func SetAttachment(account, id, reference string) {
	if len(reference) > 256 {
		return
	}
	ensure()
	mu.Lock()
	defer mu.Unlock()
	t := resolveUnlocked(account, id)
	if t == nil || t.Account != account || t.Attachment == reference {
		return
	}
	t.Attachment = reference
	save()
}

// Attachment returns the caller's conversation reference under the store lock.
func Attachment(account, id string) string {
	ensure()
	mu.RLock()
	defer mu.RUnlock()
	if t := resolveUnlocked(account, id); t != nil && t.Account == account {
		return t.Attachment
	}
	return ""
}

// RetitleWeb changes the subject of a web thread owned by account.
func RetitleWeb(account, id, subject string) bool {
	ensure()
	subject = strings.TrimSpace(subject)
	if subject == "" {
		return false
	}
	mu.Lock()
	defer mu.Unlock()
	t := resolveUnlocked(account, id)
	if t == nil || t.Account != account || t.Client != WebClient {
		return false
	}
	t.Subject = subject
	save()
	return true
}
