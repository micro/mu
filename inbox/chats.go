package inbox

import (
	"context"
	"html"
	"net/url"
	"sort"
	"strings"
	"time"

	"mu/internal/app"
	"mu/internal/group"
	"mu/internal/service"
	"mu/internal/thread"
	"mu/service/chat"
)

// Chat is a navigation projection, not a second message store.
type Chat struct {
	ID, Title, Context, URL, Preview string
	Agent, Group, Status             string
	Updated                          time.Time
	Shared, Unread                   bool
}

// Chats combines personal web conversations, direct rooms and accessible group rooms.
func Chats(owner string) []Chat {
	var out []Chat
	directThreads := map[string]thread.Thread{}
	for _, t := range thread.List(owner, 0) {
		if t.Imported {
			continue
		}
		if t.Client == thread.ChatClient {
			directThreads[t.Key] = t
		}
		if t.Client != thread.WebClient {
			continue
		}
		title := t.Subject
		if title == "" {
			title = "Chat with Micro"
		}
		preview := ""
		if messages := thread.Messages(owner, t.ID, 1); len(messages) > 0 {
			preview = PreviewText(messages[0].Text)
		}
		out = append(out, Chat{Agent: t.Agent, Preview: preview, ID: t.ID, Title: title, Context: "Personal", URL: "/?session=" + url.QueryEscape(t.ID), Updated: t.Updated, Unread: thread.Unread(t)})
	}
	for _, id := range chat.Mine(owner) {
		if strings.HasPrefix(id, group.RoomPrefix) {
			continue // Groups below include all accessible conversations.
		}
		if !chat.Member(id, owner) {
			continue
		}
		var names []string
		for _, member := range chat.Members(id) {
			if member != owner {
				names = append(names, "@"+member)
			}
		}
		title := strings.Join(names, ", ")
		if title == "" {
			title = "Private chat"
		}
		row := Chat{ID: id, Title: title, Context: "Person", Agent: "none", URL: "/chat?id=" + url.QueryEscape(id)}
		preview, at, known := chat.DirectPreview(owner, id)
		if t, ok := directThreads[id]; ok {
			row.Unread = thread.Unread(t)
			row.Updated = t.Updated
			// Room clearing removes its transcript, not the separate account
			// archive. Never show archived content as the current room preview
			// while its source is unknown or known to be empty.
			if known && !at.IsZero() {
				if messages := thread.Messages(owner, t.ID, 1); len(messages) > 0 && messages[0].At.Equal(at) {
					row.Preview = PreviewText(messages[0].Text)
				}
			}
		}
		// Older rooms and incoming web messages may not have an account-local
		// thread yet. Use the member-checked, bounded service preview, which
		// is hydrated in the background and updated only after a durable post.
		if known {
			row.Updated = at
			if row.Preview == "" {
				row.Preview = PreviewText(preview)
			}
		}

		out = append(out, row)
	}
	out = append(out, sharedChats(owner)...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Updated.Equal(out[j].Updated) {
			return out[i].ID < out[j].ID
		}
		return out[i].Updated.After(out[j].Updated)
	})
	return out
}

// sharedChats avoids doing personal transcript or thread work just to show
// the group rows in Inbox.
func sharedChats(owner string) []Chat {
	return sharedChatRows(owner, false)
}

func sharedChatRows(owner string, unreadOnly bool) []Chat {
	var out []Chat
	gs, _, err := group.List(owner)
	if err == nil {
		for _, g := range gs {
			rooms, err := group.Conversations(g.ID, owner)
			if err != nil {
				continue
			}
			for _, c := range rooms {
				unread := g.Activity[c.ID].After(g.Seen[owner+"/"+c.ID])
				if unreadOnly && !unread {
					continue
				}
				var messages chat.MessagesResponse
				if err := (chat.Server{}).Messages(service.WithAccount(context.Background(), owner), &chat.MessagesRequest{Room: c.ID}, &messages); err != nil {
					continue
				}
				preview, at := "", c.Created
				if g.Activity[c.ID].After(at) {
					at = g.Activity[c.ID]
				}
				if len(messages.Messages) > 0 {
					last := messages.Messages[len(messages.Messages)-1]
					preview = PreviewText(last.Content)
					if last.Timestamp.AsTime().After(at) {
						at = last.Timestamp.AsTime()
					}
				}
				if at.IsZero() {
					at = c.Created
				}
				out = append(out, Chat{Agent: c.Agent, Group: g.ID, ID: c.ID, Title: c.Name, Context: g.Name, URL: "/chat?id=" + url.QueryEscape(c.ID), Preview: preview, Updated: at, Shared: true, Unread: unread})
			}
		}
	}
	return out
}

// MarkDirectRoomSeen updates the existing inbox thread when its member opens
// the room in the web UI. It never creates a thread or changes another member.
func MarkDirectRoomSeen(owner, room string) {
	if !chat.Private(room) || strings.HasPrefix(room, group.RoomPrefix) || !chat.Member(room, owner) {
		return
	}
	if t := thread.Find(owner, thread.ChatClient, room); t != nil {
		thread.MarkSeen(owner, t.ID)
	}
}

func ChatRow(c Chat) string {
	unread := ""
	if c.Unread {
		unread = `<span class="unread-dot" aria-label="Unread"></span>`
	}
	when := `<span></span>`
	if !c.Updated.IsZero() {
		when = `<time datetime="` + c.Updated.Format(time.RFC3339) + `">` + html.EscapeString(app.TimeAgo(c.Updated)) + `</time>`
	}
	return `<a class="conversation-row" href="` + html.EscapeString(c.URL) + `"><span class="conversation-title">` + unread + html.EscapeString(c.Title) + `</span>` + when + `<span class="conversation-context">` + html.EscapeString(c.Context) + app.WorkBadge(c.Status) + `</span><span class="conversation-preview">` + html.EscapeString(c.Preview) + `</span></a>`
}

func invitations(owner, csrf string) string {
	_, pending, err := group.List(owner)
	if err != nil || len(pending) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(`<section class="record-card"><h2>Group invitations</h2>`)
	for _, p := range pending {
		b.WriteString(`<div class="collection-item"><span><strong>` + html.EscapeString(p.Name) + `</strong><span class="metadata-row">Invited by @` + html.EscapeString(p.InvitedBy) + `</span></span><form class="form-actions" method="post" action="/groups">` + app.CSRFField(csrf) + `<input type="hidden" name="id" value="` + html.EscapeString(p.ID) + `"><button name="action" value="accept">Join chat</button><button name="action" value="decline">Decline</button></form></div>`)
	}
	b.WriteString(`</section>`)
	return b.String()
}
