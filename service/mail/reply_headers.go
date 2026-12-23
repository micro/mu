package mail

import "strings"

// A reply form identifies a row on this server. Only the message's wire
// identity can correlate it with a different server's copy.
type replyHeaders struct {
	local, parent, references string
}

func resolveReply(owner, id string) (replyHeaders, bool) {
	if id == "" {
		return replyHeaders{}, true
	}
	mutex.RLock()
	defer mutex.RUnlock()
	m := MessageUnlocked(id)
	if m == nil && wireID(id) {
		m = byMessageIDUnlocked(id)
	}
	if owner == "" || m == nil || (m.ToID != owner && !sentBy(m, owner)) {
		return replyHeaders{}, false
	}
	h := replyHeaders{local: m.ID}
	parent := strings.TrimSpace(m.MessageID)
	if !wireID(parent) {
		// Imported history can lack a usable Message-ID. Never substitute
		// a database key or invent an ID the correspondent has never seen.
		return h, true
	}
	h.parent = parent
	h.references = mailReferences(m.References, m.InReplyTo, parent)
	return h, true
}

func wireID(id string) bool {
	return len(id) > 2 && len(id) <= 980 && id[0] == '<' && id[len(id)-1] == '>' &&
		!strings.ContainsAny(id[1:len(id)-1], "<> \t\r\n\x00")
}

// Keep the newest complete IDs within the SMTP line limit, with the
// immediate parent last. Older mail may have In-Reply-To alone.
func mailReferences(chain, fallback, parent string) string {
	if !wireID(parent) {
		return ""
	}
	if strings.TrimSpace(chain) == "" {
		chain = fallback
	}
	out := parent
	for _, ref := range referenceIDs(chain) {
		if !wireID(ref) || ref == parent {
			continue
		}
		if len(ref)+1+len(out) > 980 {
			break
		}
		out = ref + " " + out
	}
	return out
}

// A submitting client may be replying to mail absent from this store.
func submittedReply(owner, parent, refs string) replyHeaders {
	h := replyHeaders{parent: parent, references: refs}
	mutex.RLock()
	defer mutex.RUnlock()
	if m := parentOf(Delivery{InReplyTo: parent, References: refs}); m != nil && (m.ToID == owner || sentBy(m, owner)) {
		h.local = m.ID
	}
	return h
}
