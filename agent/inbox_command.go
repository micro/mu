package agent

import (
	"strings"
	"time"

	"mu/inbox"
	"mu/internal/auth"
	"mu/internal/thread"
)

// Only server-observed IDs and timestamps can be used for a short follow-up.
type inboxTarget struct {
	ID      string    `json:"id"`
	Through time.Time `json:"through"`
}

func previousInboxTarget(owner, conversation string) (inboxTarget, bool) {
	if conversation == "" {
		return inboxTarget{}, false
	}
	msgs := thread.Messages(owner, conversation, 2)
	if len(msgs) != 2 || msgs[0].Role != thread.RoleAgent || msgs[1].Role != thread.RolePerson || msgs[1].From != "" {
		return inboxTarget{}, false
	}
	flowMu.RLock()
	defer flowMu.RUnlock()
	f := flowStore[msgs[0].Workflow]
	if f == nil || f.AccountID != owner || f.ThreadID != conversation || f.Status != "done" || f.ReviewedInbox == nil {
		return inboxTarget{}, false
	}
	return *f.ReviewedInbox, true
}

func inboxCommand(owner, prompt string, opts *QueryOpts) (string, bool) {
	if owner == "" || strings.HasPrefix(owner, "group:") || !defaultMicroChat(*opts) || opts.NoTools || opts.anonymousTools || opts.demo || len(opts.Context.Messages) > 0 || opts.Extra != "" {
		return "", false
	}
	q := strings.TrimRight(strings.ToLower(strings.Join(strings.Fields(prompt), " ")), ".?!")
	q = strings.TrimPrefix(strings.TrimSuffix(q, " please"), "please ")
	q = strings.ReplaceAll(q, "’", "'")
	q = strings.ReplaceAll(q, "summarize", "summarise")
	switch q {
	case "mark as read", "mark it as read", "mark that as read", "mark it read", "mark that read", "mark read":
		if opts.Context.InboxID != "" {
			return "", false
		}
		target, ok := previousInboxTarget(owner, opts.Thread)
		if !ok {
			return "", false
		}
		if err := auth.CheckPostRate(owner); err != nil {
			return "I couldn't mark it read. Please try again later.", true
		}
		state, err := inbox.MarkReviewed(owner, target.ID, target.Through)
		if err != nil {
			return "I couldn't verify that conversation's read status.", true
		}
		if state.Unread {
			return "The conversation still has unread messages.", true
		}
		if state.Remaining == 0 {
			return "Marked as read. No unread conversations remain.", true
		}
		return "Marked as read.", true
	case "summarise my unread inbox conversations. which need a reply", "summarise my unread inbox conversations", "what's unread in my inbox", "what is unread in my inbox", "what's unread", "check my unread inbox", "show me my unread inbox conversations", "summarise my unread inbox", "what's unread in the inbox", "what is unread in the inbox":
	default:
		return "", false
	}
	opts.inboxReview = true
	rows := inbox.UnreadRows(owner)
	if len(rows) == 0 {
		return "You have no unread conversations.", true
	}
	if len(rows) != 1 {
		return "", false
	}
	row := rows[0]
	if row.Client != thread.WhatsAppClient && row.Client != thread.SMSClient {
		return "", false
	}
	msgs := thread.Messages(owner, row.ID, 2)
	if len(msgs) != 2 || msgs[0].Role != thread.RolePerson || msgs[0].From != "" || msgs[1].Role != thread.RoleAgent || msgs[1].From != "" || strings.Contains(msgs[1].Text, "?") || strings.TrimSpace(msgs[1].Text) == "" || !msgs[1].At.Equal(row.Updated) {
		return "", false
	}
	channel := "WhatsApp"
	if row.Client == thread.SMSClient {
		channel = "SMS"
	}
	if opts.reviewTarget != nil {
		*opts.reviewTarget = inboxTarget{row.ID, row.Updated}
	}
	return "One unread " + channel + " conversation. Micro replied to your last message. No reply needed.", true
}
