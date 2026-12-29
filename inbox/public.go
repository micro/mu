package inbox

import (
	"encoding/json"
	"mu/internal/api"
	"mu/internal/group"
	"mu/internal/thread"
	"time"
)

func PublicOperations() []api.Operation {
	id := api.ToolParam{Name: "id", Type: "string", Description: "An owned conversation ID.", Required: true}
	limit := api.ToolParam{Name: "limit", Type: "integer", Description: "Maximum items, 1–100; default 20."}
	ops := []api.Operation{
		{Workspace: true, Name: "inbox_unread", Description: "Read the Micro Inbox Unread view including local and shared chats. Returns the total and latest 20. Use inbox_mark_read only when asked.", Handle: func(owner string, _ json.RawMessage) (any, error) { return UnreadSummary(owner) }},
		{Workspace: true, Name: "inbox_list", Description: "List recent conversations across channels. Reading this list does not mark messages read.", Params: []api.ToolParam{limit}, Handle: func(account string, raw json.RawMessage) (any, error) {
			var req struct {
				Limit int `json:"limit"`
			}
			if err := api.Decode(raw, &req); err != nil {
				return nil, err
			}
			n, err := publicLimit(req.Limit)
			if err != nil {
				return nil, err
			}
			return map[string]any{"conversations": thread.List(account, n)}, nil
		}},
		{Workspace: true, Name: "inbox_read", Description: "Read the latest messages of a conversation without changing its unread state. Use agent_ask with its thread ID to ask about it.", Params: []api.ToolParam{id, limit}, Handle: func(account string, raw json.RawMessage) (any, error) {
			var req struct {
				ID    string `json:"id"`
				Limit int    `json:"limit"`
			}
			if err := api.Decode(raw, &req); err != nil {
				return nil, err
			}
			n, err := publicLimit(req.Limit)
			if err != nil {
				return nil, err
			}
			t := thread.Get(account, req.ID)
			if t == nil {
				return nil, api.Fail(404, "not_found", "No conversation with that ID")
			}
			return map[string]any{"conversation": t, "messages": thread.Messages(account, req.ID, n)}, nil
		}},
	}
	for _, seen := range []bool{true, false} {
		seen := seen
		name := "inbox_mark_unread"
		description := "Mark a conversation unread."
		if seen {
			name = "inbox_mark_read"
			description = "Mark a conversation read."
		}
		params := []api.ToolParam{id}
		if seen {
			params[0].Required = false
			params = append(params, api.ToolParam{Name: "all", Type: "boolean", Description: "Only for an explicit request to mark the entire Inbox read."})
			description = "Mark an Inbox conversation read by id, or all=true for all conversations. Only on user request."
		}
		ops = append(ops, api.Operation{Workspace: true, Name: name, Description: description, Writes: true, Params: params, Handle: func(account string, raw json.RawMessage) (any, error) {
			var req struct {
				All bool   `json:"all"`
				ID  string `json:"id"`
			}
			if err := api.Decode(raw, &req); err != nil {
				return nil, err
			}
			if seen && (req.All || thread.Get(account, req.ID) == nil) {
				return MarkInboxRead(account, req.ID, req.All)
			}
			if t := thread.Get(account, req.ID); t == nil || t.Held {
				return nil, api.Fail(404, "not_found", "No conversation with that ID")
			}
			if seen {
				return MarkReviewed(account, req.ID, time.Now().UTC())
			}
			thread.MarkUnread(account, req.ID)
			return readState(account, req.ID)
		}})
	}
	return ops
}
func publicLimit(n int) (int, error) {
	if n == 0 {
		n = 20
	}
	if n < 1 || n > 100 {
		return 0, api.Fail(400, "invalid_arguments", "Limit must be between 1 and 100")
	}
	return n, nil
}

func UnreadSummary(owner string) (json.RawMessage, error) {
	all := UnreadRows(owner)
	items := make([]map[string]string, 0, min(20, len(all)))
	for _, t := range all[:min(20, len(all))] {
		subject := []rune(t.Subject)
		items = append(items, map[string]string{"id": t.ID, "channel": t.Client, "subject": string(subject[:min(len(subject), 160)])})
	}
	b, err := json.Marshal(map[string]any{"unread": len(all), "items": items})
	return b, err
}

func MarkInboxRead(owner, id string, all bool) (json.RawMessage, error) {
	if owner == "" || all == (id != "") {
		return nil, api.Fail(400, "invalid_arguments", "provide one Inbox conversation id or all=true")
	}
	// Keep anything arriving during the operation unread, as in the Inbox UI.
	reviewed := time.Now().UTC()
	var ids []string
	matched := false
	for _, t := range UnreadRows(owner) {
		if all || t.ID == id {
			matched = true
			if t.Group != "" {
				group.MarkReadThrough(t.Group, owner, t.ID, reviewed)
			} else {
				ids = append(ids, t.ID)
			}
		}
	}
	if !all && !matched {
		return nil, api.Fail(400, "invalid_arguments", "no matching unread Inbox conversation; refresh with inbox_unread")
	}
	thread.MarkSeenThrough(owner, ids, reviewed)
	b, err := json.Marshal(map[string]int{"unread": len(UnreadRows(owner))})
	return b, err
}

// MarkReviewed advances only through the item that was shown. A newer arrival
// stays unread, even if it landed between the review and the user's reply.
func MarkReviewed(owner, id string, through time.Time) (ReadState, error) {
	thread.MarkSeenThrough(owner, []string{id}, through)
	return readState(owner, id)
}

type ReadState struct {
	ID        string `json:"id"`
	Unread    bool   `json:"unread"`
	Remaining int    `json:"remaining"`
}

func readState(owner, id string) (ReadState, error) {
	t := thread.Get(owner, id)
	if t == nil || t.Held {
		return ReadState{}, api.Fail(404, "not_found", "Conversation unavailable")
	}
	return ReadState{ID: id, Unread: thread.Unread(*t), Remaining: len(UnreadRows(owner))}, nil
}
