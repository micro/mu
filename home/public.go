package home

import (
	"encoding/json"
	"mu/account"
	"mu/inbox"
	"mu/internal/api"
	"mu/internal/auth"
)

func PublicOperations() []api.Operation {
	return []api.Operation{
		{Workspace: true, Name: "home_activity", Description: "Read the latest 25 entries on Recent activity, including scheduled work needing attention.", Handle: func(owner string, _ json.RawMessage) (any, error) {
			rows := recentActivity(owner)
			return rows[:min(len(rows), 25)], nil
		}},
		{Workspace: true, Name: "home_feed", Description: "List visible Feed cards and topic preferences. Use each service for live content.", Handle: func(owner string, _ json.RawMessage) (any, error) {
			prefs := auth.FeedSettings(owner)
			cards := feedCardOptions()
			for _, k := range prefs.Hidden {
				delete(cards, k)
			}
			return map[string]any{"cards": cards, "news": prefs.News, "markets": prefs.Markets, "video": prefs.Video}, nil
		}},
		{Workspace: true, Name: "home_apps", Description: "List the app shortcuts pinned on Home.", Handle: func(owner string, _ json.RawMessage) (any, error) {
			rows, err := launcherShortcuts(owner)
			if err != nil {
				return nil, err
			}
			out := []map[string]string{}
			for _, v := range rows {
				out = append(out, map[string]string{"name": v.Name, "slug": v.Slug})
			}
			return out, nil
		}},
		{Workspace: true, Name: "home_overview", Description: "Read Home's personal update, upcoming events, recent Inbox items, agents, pinned services and world brief.", Handle: func(owner string, _ json.RawMessage) (any, error) {
			acc, err := auth.GetAccount(owner)
			if err != nil {
				return nil, err
			}
			view, err := homeOverview(owner)
			if err != nil {
				return nil, err
			}
			line, _ := personalUpdate(acc, account.LocalNow(owner))
			return map[string]any{"overview": view, "update": line, "unread": len(inbox.UnreadRows(owner))}, nil
		}},
		{Workspace: true, Name: "home_library", Description: "List your Library by most recently updated, optionally filtering by type. Returns titles and links only.", Params: []api.ToolParam{{Name: "type", Type: "string", Description: "note, document, app or file"}, {Name: "offset", Type: "integer", Description: "Number of rows to skip"}}, Handle: func(owner string, raw json.RawMessage) (any, error) {
			var req struct {
				Type   string
				Offset int
			}
			if err := api.Decode(raw, &req); err != nil {
				return nil, err
			}
			switch req.Type {
			case "", "note", "document", "app", "file":
			default:
				return nil, api.Fail(400, "invalid_arguments", "Unknown Library type")
			}
			if req.Offset < 0 {
				return nil, api.Fail(400, "invalid_arguments", "Invalid offset")
			}
			rows := libraryItems(owner, req.Type)
			out := []map[string]any{}
			start := min(len(rows), req.Offset)
			for _, r := range rows[start:min(len(rows), start+30)] {
				out = append(out, map[string]any{"title": r.title, "type": r.kind, "url": r.href, "updated": r.updated})
			}
			return map[string]any{"items": out, "total": len(rows)}, nil
		}},
	}
}
