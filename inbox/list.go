package inbox

import (
	"mu/internal/app"
	"mu/internal/google"
	"mu/internal/thread"
	"sort"
	"time"
)

// An item keeps the source identity needed for the next action. Gmail is a
// read-only page supplement with a separate grant, never an owned thread.
type item struct {
	t     *thread.Thread
	chat  *Chat
	gmail *google.GmailMessage
	at    time.Time
}

func (i item) unread() bool {
	if i.chat != nil {
		return i.chat.Unread
	}
	return i.t != nil && thread.Unread(*i.t)
}

// list is the account-scoped Inbox selection shared by the page, counters,
// workspace actions and MUCP. Apply limits after combining channels.
func list(owner, box, filter string, limit int) []item {
	if owner == "" {
		return nil
	}
	var rows []item
	for _, t := range inboxThreads(owner, "/inbox/"+box) {
		if matches(filter, t) {
			rows = append(rows, item{t: &t, at: t.Updated})
		}
	}
	if box == "" && (filter == "all" || filter == "chat" || filter == "unread") {
		for _, c := range sharedChatRows(owner, filter == "unread") {
			rows = append(rows, item{chat: &c, at: c.Updated})
		}
		sort.SliceStable(rows, func(i, j int) bool { return rows[i].at.After(rows[j].at) })
	}
	if limit > 0 && len(rows) > limit {
		return rows[:limit]
	}
	return rows
}
func matches(filter string, t thread.Thread) bool {

	if client := app.InboxClient(filter); client != "" {
		return t.Client == client
	}
	switch filter {
	case "messages":
		return t.Client == thread.SMSClient || t.Client == thread.WhatsAppClient
	case "unread":
		return thread.Unread(t)
	case "saved":
		return t.Saved
	case "sent":
		return thread.Sent(t.Account, t.ID)
	}
	return true
}
