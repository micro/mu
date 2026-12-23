// Package event carries service facts. Durable records use Commit and Consume;
// older integrations and transient hints use Publish and Subscribe.
package event

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"go-micro.dev/v6/broker"

	"mu/internal/service"
)

// Event types
const (
	RefreshHNComments  = "refresh_hn_comments"
	IndexComplete      = "index_complete"
	NewArticleMetadata = "new_article_metadata"
	GenerateSummary    = "generate_summary"
	SummaryGenerated   = "summary_generated"
	GenerateTag        = "generate_tag"
	TagGenerated       = "tag_generated"

	// MailReceived is a non-spam message delivered to a local account.
	//
	// service/mail publishes it and knows nothing about who cares. It used to
	// be mail.OnNewMail, a function variable the service declared and
	// internal/server filled in — one of six hooks that existed so a service
	// could reach up into the agent, which is the direction the layering
	// forbids: a service answers a question about state, an agent decides
	// which question to ask.
	//
	// Mail arriving is a fact, not a call. Anything that wants to act on it
	// subscribes.
	//
	// Data: message, holding the whole InboundMail as JSON.
	MailReceived = "mail_received"

	// ArrivalHeld is a conversation put in the record and not let in.
	//
	// Published by whatever recorded it, once, after the hold. A gatekeeper
	// subscribes and decides — see agent/gate — and this is the topic rather
	// than the channel's own because the question is identical whatever carried
	// it: a text from an unknown number, a federated chat from an unknown JID
	// and mail from a stranger are one question asked three times.
	//
	// It carries the thread rather than the message. The recorder has already
	// opened the conversation and put the words in it, so a subscriber that was
	// handed the text would have to find the thread again to act on it.
	//
	// Data: account, thread, client, from.
	ArrivalHeld = "arrival_held"

	// Activity is one thing that happened, in a line, with somewhere to
	// go and read it: a post published, a video found, a headline broken, an
	// image generated.
	//
	// It is what service/stream renders, and the reason it is a fact on the
	// bus rather than a call into stream is the rule about sideways imports —
	// a service that called stream would be two services read together,
	// changed together and moved together. Announcing costs the publisher
	// nothing and names nobody: stream is one subscriber and there is room
	// for others.
	//
	// Data: service, text, url, account. An empty account means everybody may
	// see it; a set one means only that account may.
	Activity = "activity"

	// AccountCreated is a new account on this instance.
	//
	// A fact, deliberately, and not a notification. internal/auth knows an
	// account was made and has no business knowing that somebody wants to be
	// told about it — that is a product requirement, and a building block that
	// encodes one stops being reusable by anything that decides differently.
	// Whether it is worth waking an operator for is admin's judgement; see
	// admin/alert.go, which subscribes.
	//
	// The same inversion mail.OnNewMail made, for the same reason: the
	// alternative is a function variable somebody fills in at boot, which is an
	// import the compiler cannot see.
	//
	// Data: account, name, first ("true" when it is the instance's first).
	AccountCreated = "account_created"

	// ContentPublished is something somebody wrote that is now visible: a
	// post, a reply, an app description, an answer the agent gave in public.
	//
	// A fact, and deliberately not a request to moderate it. Whether it should
	// be hidden is a judgement made by a model, and a service asking for that
	// judgement is a service asking the model what its own answer should be —
	// the rule work exists to honour and the one this replaces a
	// violation of. service/social, service/blog and service/apps each called
	// a classifier through a function variable filled in at boot by, of all
	// things, service/chat: an import the compiler could not see, from three
	// services to a fourth, and moderation for the whole instance silently off
	// if that fourth one ever failed to load.
	//
	// Now they say what happened and stop. agent/modbot subscribes.
	//
	// The event is deliberately a reference, never a copy of what somebody
	// wrote. A subscriber must re-read the canonical service record and verify
	// that the referenced revision is still explicitly public before it sends
	// anything to a model or changes visibility. That keeps private drafts and
	// stale edits out of the moderation plane.
	//
	// Data: kind, id, owner, revision.
	ContentPublished = "content_published"
	ContentReported  = "content_reported"
	// ContentHidden and ContentRestored are visibility facts. They carry only
	// the canonical resource reference; Modbot re-fetches the current public
	// record before recording or notifying anybody. Keeping them in the same
	// durable commit as flags.json closes the crash window between a takedown
	// or restore and its author notice.
	ContentHidden   = "content_hidden"
	ContentRestored = "content_restored"
)

// PublicationContent is the canonical public state a moderation consumer may
// inspect after receiving a reference. Services return this from a read-only
// lookup; it is never placed on the broker.
type PublicationContent struct {
	CreatedAt time.Time

	Kind     string
	ID       string
	Owner    string
	Revision string
	Title    string
	Text     string
}

// PublicationChanged says the current revision of a public resource may need
// review. It is also emitted when a resource is withdrawn: the consumer then
// re-fetches it, sees that it is no longer public and does nothing. This is how
// an in-flight review is prevented from acting on content that was edited or
// made private after it was queued.
func PublicationChanged(kind, id, owner, revision string) {
	if kind == "" || id == "" || owner == "" || revision == "" {
		return
	}
	// Durable references survive restarts; legacy broker hints remain for
	// observers that do not require reliable delivery.
	if err := Commit(nil, Record{Type: ContentPublished, Service: kind, Account: owner, Resource: id, Version: revision}); err != nil {
		// The service has already saved its resource. Modbot also reconciles
		// canonical public revisions on startup to recover this boundary.
		fmt.Printf("publication outbox: %s %s: %v\n", kind, id, err)
	}
	Publish(Event{Type: ContentPublished, Data: map[string]interface{}{
		"kind":     kind,
		"id":       id,
		"owner":    owner,
		"revision": revision,
	}})
}

// PublicationRevision is a stable, opaque identity for the exact resource
// state reviewed. It intentionally includes visibility supplied by the owning
// service, so a publish, edit or withdrawal cannot share a revision.
func PublicationRevision(parts ...string) string {
	h := sha256.New()
	for _, part := range parts {
		_, _ = fmt.Fprintf(h, "%d:", len(part))
		_, _ = h.Write([]byte(part))
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

// Announce records one thing that happened, for whoever is listening.
//
// service is the name it came from, which is what the timeline shows it under
// and where the icon comes from. url may be empty. account should be set only
// when the fact is somebody's own — a message that arrived, an image they
// generated — and then only that account ever sees it. Getting that wrong is
// how a public timeline came to be carrying people's mail; see purgePrivate in
// service/stream.
func Announce(service, text, url, account string) {
	if service == "" || text == "" {
		return
	}
	Publish(Event{Type: Activity, Data: map[string]interface{}{
		"service": service,
		"text":    text,
		"url":     url,
		"account": account,
	}})
}

// Event represents a data event.
type Event struct {
	Type string
	Data map[string]interface{}
}

// Subscription represents an active subscription. Callers range over Chan.
type Subscription struct {
	Chan chan Event

	sub    broker.Subscriber
	mu     sync.Mutex
	closed bool
}

// Subscribe creates a channel-based subscription for a specific event type,
// backed by a broker subscription on that topic.
func Subscribe(eventType string) *Subscription {
	s := &Subscription{Chan: make(chan Event, 10)}

	sub, err := service.Broker().Subscribe(eventType, func(e broker.Event) error {
		var data map[string]interface{}
		if m := e.Message(); m != nil && len(m.Body) > 0 {
			_ = json.Unmarshal(m.Body, &data)
		}
		ev := Event{Type: eventType, Data: data}

		// Non-blocking send, guarded so a concurrent Close can't cause a send on
		// a closed channel. Preserves the original drop-if-full semantics.
		s.mu.Lock()
		if !s.closed {
			select {
			case s.Chan <- ev:
			default:
			}
		}
		s.mu.Unlock()
		return nil
	})
	if err == nil {
		s.sub = sub
	}
	return s
}

// Close stops delivery and closes the channel so a ranging consumer exits.
func (s *Subscription) Close() {
	s.mu.Lock()
	if !s.closed {
		s.closed = true
		close(s.Chan)
	}
	s.mu.Unlock()

	if s.sub != nil {
		_ = s.sub.Unsubscribe()
	}
}

// Publish sends an event to all subscribers of its type via the broker.
func Publish(e Event) {
	body, err := json.Marshal(e.Data)
	if err != nil {
		body = nil
	}
	_ = service.Broker().Publish(e.Type, &broker.Message{Body: body})
}
