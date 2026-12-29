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
			rows := list(account, "", "all", n)
			conversations := make([]conversationState, 0, len(rows))
			for _, row := range rows {
				conversations = append(conversations, row.conversationState())
			}
			return map[string]any{"conversations": conversations}, nil
		}},
		{Workspace: true, Name: "inbox_read", Description: "Read the latest messages of a conversation without changing its unread state. Use the ID returned by inbox_list or inbox_unread.", Params: []api.ToolParam{id, limit}, Handle: func(account string, raw json.RawMessage) (any, error) {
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
			c, messages, err := read(account, req.ID, n)
			if err != nil {
				return nil, err
			}
			return map[string]any{"conversation": c, "messages": messages}, nil
		}},
	}
	for _, seen := range []bool{true, false} {
		seen := seen
		name := "inbox_mark_unread"
		description := "Mark a personal conversation unread."
		if seen {
			name = "inbox_mark_read"
			description = "Mark a conversation read."
		}
		params := []api.ToolParam{id}
		if seen {
			params[0].Required = false
			params = append(params, api.ToolParam{Name: "through", Type: "string", Description: "For a single item, pass its updated timestamp from the Inbox review. Newer arrivals stay unread."})
			params = append(params, api.ToolParam{Name: "all", Type: "boolean", Description: "Only for an explicit request to mark the entire Inbox read."})
			description = "Mark an Inbox conversation read by id, or all=true for all conversations. Only on user request."
		}
		ops = append(ops, api.Operation{Workspace: true, Name: name, Description: description, Writes: true, Params: params, Handle: func(account string, raw json.RawMessage) (any, error) {
			var req struct {
				Through string `json:"through"`
				All     bool   `json:"all"`
				ID      string `json:"id"`
			}
			if err := api.Decode(raw, &req); err != nil {
				return nil, err
			}
			if req.Through != "" {
				through, err := time.Parse(time.RFC3339Nano, req.Through)
				if err != nil || through.IsZero() || req.All || !seen || req.ID == "" {
					return nil, api.Fail(400, "invalid_arguments", "through needs a single Inbox item and its RFC3339 timestamp")
				}
				return MarkReviewed(account, req.ID, through)
			}
			if seen && req.All {
				return MarkInboxRead(account, req.ID, true)
			}
			return changeRead(account, req.ID, seen, time.Now().UTC())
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
		items = append(items, map[string]string{"id": t.ID, "channel": t.Client, "updated": t.Updated.UTC().Format(time.RFC3339Nano), "subject": string(subject[:min(len(subject), 160)])})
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
	return changeRead(owner, id, true, through)
}

type ReadState struct {
	ID        string `json:"id"`
	Unread    bool   `json:"unread"`
	Remaining int    `json:"remaining"`
}

func changeRead(owner, id string, seen bool, through time.Time) (ReadState, error) {
	c, err := setRead(owner, id, seen, through)
	if err != nil {
		return ReadState{}, err
	}
	return ReadState{ID: c.ID, Unread: c.IsUnread, Remaining: len(UnreadRows(owner))}, nil
}
