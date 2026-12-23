package mail

import (
	"bytes"
	stdmail "net/mail"
	"strings"
	"testing"
)

func TestReplyAcrossIndependentMailStores(t *testing.T) {
	resetRestoreMailStore(t)
	loadCopy := func(m *Message) {
		mutex.Lock()
		defer mutex.Unlock()
		setMessages([]*Message{m})
	}
	const root = "<first@a.test>"
	loadCopy(&Message{ID: "local-b", MessageID: root, ToID: "bob", FromID: "alice@a.test"})
	if _, ok := resolveReply("mallory", "local-b"); ok {
		t.Fatal("foreign reply target accepted")
	}
	h, ok := resolveReply("bob", "local-b")
	if !ok || h.local != "local-b" {
		t.Fatal(h)
	}
	raw, id := buildExternal("Bob", "bob@b.test", "", "alice@a.test", "Re: Lunch", "Yes", "", h.parent, h.references)
	msg, err := stdmail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	parent, refs := msg.Header.Get("In-Reply-To"), msg.Header.Get("References")
	if parent != root || refs != root || bytes.Contains(raw, []byte("local-b")) {
		t.Fatal(msg.Header)
	}
	loadCopy(&Message{ID: "local-a", MessageID: root, FromID: "alice"})
	for _, p := range []string{parent, ""} {
		if got := submittedReply("alice", p, refs); got.local != "local-a" {
			t.Fatal(got)
		}
	}
	loadCopy(&Message{ID: "answer-a", MessageID: id, InReplyTo: parent, References: refs, ToID: "alice"})
	next, ok := resolveReply("alice", "answer-a")
	if !ok || next.parent != id || next.references != root+" "+id {
		t.Fatal(next)
	}
}

func TestReplyReferencesBounded(t *testing.T) {
	got := mailReferences(strings.Repeat("<older@a.test> ", 100)+"bad <recent@a.test>", "", "<parent@a.test>")
	if len(got) > 980 || strings.Contains(got, "bad") || !strings.HasSuffix(got, "<recent@a.test> <parent@a.test>") {
		t.Fatal(got)
	}
}
