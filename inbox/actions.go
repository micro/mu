package inbox

import (
	"context"
	"mu/internal/api"
	"mu/internal/group"
	"mu/internal/service"
	"mu/internal/thread"
	"mu/service/chat"
	"time"
)

// conversationState keeps the existing thread JSON fields for local conversations.
// A room is a view of the shared chat, never a new personal thread.
type conversationState struct {
	thread.Thread
	IsUnread bool   `json:"unread"`
	Group    string `json:"group,omitempty"`
}

func (i item) conversationState() conversationState {
	if c := i.chat; c != nil {
		return conversationState{Thread: thread.Thread{ID: c.ID, Subject: c.Title, Client: "group", Updated: c.Updated}, IsUnread: c.Unread, Group: c.Group}
	}
	return conversationState{Thread: *i.t, IsUnread: i.unread()}
}

func lookup(owner, id string) (conversationState, error) {
	if owner != "" && id != "" {
		if t := thread.Get(owner, id); t != nil {
			if !t.Held {
				return (item{t: t}).conversationState(), nil
			}
		} else if group.RoomGroup(id) != "" {
			for _, c := range sharedChatRows(owner, false) {
				if c.ID == id {
					return (item{chat: &c}).conversationState(), nil
				}
			}
		}
	}
	return conversationState{}, api.Fail(404, "not_found", "Inbox item not found")
}

func read(owner, id string, limit int) (conversationState, []thread.Message, error) {
	c, err := lookup(owner, id)
	if err != nil {
		return c, nil, err
	}
	if c.Group == "" {
		return c, thread.Messages(owner, c.ID, limit), nil
	}
	var room chat.MessagesResponse
	if err := (chat.Server{}).Messages(service.WithAccount(context.Background(), owner), &chat.MessagesRequest{Room: id}, &room); err != nil {
		return c, nil, err
	}
	messages := room.Messages
	if limit > 0 && len(messages) > limit {
		messages = messages[len(messages)-limit:]
	}
	out := make([]thread.Message, 0, len(messages))
	for _, m := range messages {
		role := thread.RolePerson
		if m.IsAgent {
			role = thread.RoleAgent
		}
		out = append(out, thread.Message{ID: m.Id, Thread: id, From: m.Author, Text: m.Content, Role: role, At: m.Timestamp.AsTime()})
	}
	return c, out, nil
}

// setRead verifies the same owned item after the write. A newer arrival can
// legitimately keep it unread beyond the review time.
func setRead(owner, id string, seen bool, through time.Time) (conversationState, error) {
	c, err := lookup(owner, id)
	if err != nil {
		return c, err
	}
	if c.Group != "" {
		if !seen {
			return c, api.Fail(400, "invalid_arguments", "Shared chats cannot be marked unread")
		}
		group.MarkReadThrough(c.Group, owner, c.ID, through)
	} else {
		if seen {
			thread.MarkSeenThrough(owner, []string{c.ID}, through)
		} else {
			thread.MarkUnread(owner, c.ID)
		}
		if err := thread.Flush(); err != nil {
			return c, err
		}
	}
	return lookup(owner, c.ID)
}
