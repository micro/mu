package thread

// Going looking, on purpose.
//
// Everything else here is written and read by the machinery: a client records a
// turn, the agent asks for the last six messages, a page renders a
// conversation. None of that is a search. This is the read that somebody
// decides to do — "what did I tell it about the invoice" — and it is the one
// thing over this store that is properly a service. See service/recall.
//
// A scan rather than an index. An account holds at most maxPerAccount messages,
// the store is already in memory, and the index that exists (internal/data's
// FTS5 table) is for public content — putting private conversations in it is a
// bigger decision than making this fast. When a scan stops being fast enough,
// that decision has been earned.

import (
	"sort"
	"strings"
)

// Hit is a message that matched, with the conversation it was said on.
type Hit struct {
	Message
	Client  string `json:"client"`
	Subject string `json:"subject,omitempty"`
	// Where says which part matched: the words, the conversation's name, or
	// somebody on it. A caller showing results needs it — when the subject
	// matched, quoting a message that does not contain the query looks like a
	// bug in the search rather than an answer to it.
	Where string `json:"where,omitempty"`
}

// What matched, for Hit.Where.
const (
	InText    = "text"
	InSubject = "subject"
	InParty   = "who"
)

// Search finds messages in an account's record, most recent first.
//
// Case-insensitive substring, because the alternative is a query language
// nobody asked for and every caller here is either a person typing a phrase or
// an agent passing one on. An empty query matches nothing rather than
// everything: "search my history for ”" is a mistake, and answering it with
// the whole record is the wrong way to fail.
//
// client narrows to one — "web", "mail" — and is ignored when empty.
func Search(account, query, client string, limit int) []Hit {
	return search(account, query, client, limit, false)
}

// SearchThreads finds matching conversations, most recent first. Each thread
// appears at most once and the limit is applied only after that deduplication.
// This is for product surfaces that link to a conversation rather than to an
// individual matching message.
func SearchThreads(account, query, client string, limit int) []Hit {
	return search(account, query, client, limit, true)
}

func search(account, query, client string, limit int, distinctThreads bool) []Hit {
	query = strings.TrimSpace(query)
	if account == "" || query == "" {
		return nil
	}
	want := strings.ToLower(query)
	if limit <= 0 || limit > 200 {
		limit = 50
	}

	mu.RLock()
	defer mu.RUnlock()

	var hits []Hit
	for id, t := range owned[account] {
		if t.Canonical != "" || (client != "" && t.Client != client) {
			continue
		}

		said := false
		var latest Hit
		for _, m := range messages[id] {
			if !strings.Contains(strings.ToLower(m.Text), want) {
				continue
			}
			said = true
			hit := Hit{Message: *m, Client: t.Client,
				Subject: t.Subject, Where: InText}
			if distinctThreads {
				latest = hit
				continue
			}
			hits = append(hits, hit)
		}
		if said {
			if distinctThreads {
				hits = append(hits, latest)
			}
			continue
		}

		// The name of the conversation, and who is on it.
		//
		// This searched what was said and nothing else, which is wrong for the
		// medium most of the record arrives on: a DMARC report has an empty body
		// and everything worth finding — the word DMARC included — is in the
		// subject and the sender. Searching "dmarc" in a mailbox full of daily
		// DMARC reports returned other mail. Half the mail people look for is
		// found by who sent it or what it is called, and neither was reachable.
		//
		// One hit per conversation rather than one per message, because the
		// subject is a fact about the conversation: emitting it against every
		// message would bury every other thread that matched. The most recent
		// message carries it so a caller has something to show and a time to
		// sort on.
		where := ""
		if strings.Contains(strings.ToLower(t.Subject), want) {
			where = InSubject
		} else if partyMatches(t, want) {
			where = InParty
		}
		if where == "" {
			continue
		}
		hit := Hit{Client: t.Client, Subject: t.Subject, Where: where}
		if msgs := messages[id]; len(msgs) > 0 {
			hit.Message = *msgs[len(msgs)-1]
		} else {
			// A conversation with a subject and no messages is still a thing
			// that matched, and sorting needs a time.
			hit.Thread, hit.At = t.ID, t.Updated
		}
		hits = append(hits, hit)
	}
	sort.Slice(hits, func(i, j int) bool { return hits[i].At.After(hits[j].At) })

	if len(hits) > limit {
		hits = hits[:limit]
	}
	return hits
}

// partyMatches reports whether anybody on the conversation matches.
//
// Address and name both. Mail is found by either — "the one from Henrik" and
// "the one from henrik@example.com" are the same question — and a DMARC report
// is found only by the address, because nobody named the sender.
func partyMatches(t *Thread, want string) bool {
	for _, p := range t.Parties {
		if strings.Contains(strings.ToLower(p.Key), want) ||
			strings.Contains(strings.ToLower(p.Name), want) {
			return true
		}
	}
	return false
}
