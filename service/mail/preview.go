package mail

import (
	"context"
	"mu/internal/service"
)

type UnreadRequest struct {
	ID string `json:"id"`
}

func (Server) Unread(ctx context.Context, req *UnreadRequest, rsp *Preview) error {
	*rsp = UnreadPreview(service.AccountFrom(ctx), req.ID)
	return nil
}

// Keep bulk marking available to the mail client only.
func singleReadID(args map[string]any) bool {
	ids, ok := args["ids"].([]any)
	if len(args) != 1 || !ok || len(ids) != 1 {
		return false
	}
	id, ok := ids[0].(string)
	return ok && id != ""
}

// UnreadPreview returns a single account-owned message in oldest-first order.
// A stale cursor simply restarts at the first unread message.
func UnreadPreview(owner, id string) Preview {
	mutex.RLock()
	defer mutex.RUnlock()
	var first, second, current, following *Message
	var page Preview
	if owner == "" {
		return page
	}
	// A stable ID breaks timestamp ties without sorting or copying the mailbox.
	before := func(a, b *Message) bool {
		return b == nil || a.CreatedAt.Before(b.CreatedAt) || (a.CreatedAt.Equal(b.CreatedAt) && a.ID < b.ID)
	}
	eligible := func(m *Message) bool { return m.ToID == owner && !m.Read && !m.Spam }
	for _, m := range messages {
		if !eligible(m) {
			continue
		}
		page.Count++
		if m.ID == id {
			current = m
		}
		if before(m, first) {
			second = first
			first = m
		} else if before(m, second) {
			second = m
		}
	}
	if first == nil {
		return page
	}
	if current == nil || current == first {
		current = first
		following = second
	} else {
		for _, m := range messages {
			if eligible(m) && before(current, m) && before(m, following) {
				following = m
			}
		}
		if following == nil {
			following = first
		}
	}
	if following != nil {
		page.Next = following.ID
	}
	page.Message = &MessageView{ID: current.ID, From: current.From, Subject: current.Subject, Body: current.Body, Created: current.CreatedAt}
	return page
}

type Preview struct {
	Count   int          `json:"count"`
	Next    string       `json:"next"`
	Message *MessageView `json:"message"`
}
