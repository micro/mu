package agent

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/url"
	"strings"

	"mu/agent/studio"
	"mu/internal/notes"
	"mu/internal/service"
	"mu/service/chat"
	"mu/service/mail"
)

// Resolve one explicit source under the caller's identity. Nothing in a
// service record, including a sender or a subject, chooses the next agent.
func handoffSource(owner, key string) ContextMessage {
	ctx := service.WithAccount(context.Background(), owner)
	kind, id, _ := strings.Cut(key, ":")
	switch kind {
	case "mail":
		var rsp service.SourceResponse
		if id != "" && (mail.Server{}).Source(ctx, &service.SourceRequest{ID: id}, &rsp) == nil && rsp.Item != nil {
			return ContextMessage{Author: "Mail from " + rsp.Item.From, Text: rsp.Item.Subject + "\n" + rsp.Item.Text}
		}
	case "chat":
		var rsp chat.SourceResponse
		if id != "" && (chat.Server{}).Source(ctx, &chat.SourceRequest{Id: id}, &rsp) == nil && rsp.Item != nil {
			return ContextMessage{Author: "Chat from " + rsp.Item.From, Text: rsp.Item.Text}
		}
	default:
		title := strings.TrimPrefix(key, "note:")
		return ContextMessage{Author: "Note: " + title, Text: notes.Get(owner, title)}
	}
	return ContextMessage{}
}

// Never copy the parent history, model instructions, permission set or token.
func studioHandoff(r AskRequest) string {
	target, label := studio.ID, "Studio"
	if r.Agent == studio.ID {
		target, label = DefaultPlatformAgent, "Micro"
	}
	title, objective, ok := strings.Cut(strings.TrimPrefix(r.Text, "/"+target+" "), "\n")
	title, objective = strings.TrimSpace(title), strings.TrimSpace(objective)
	if !ok || title == "" || objective == "" || r.MessageRef == "" {
		return "Use /" + target + " followed by a note title, mail:ID or chat:ID, then put the task on the next line."
	}
	if strings.HasPrefix(objective, "/") {
		return "Use a plain-language task for the receiving agent."
	}
	if _, err := assistantAgent(r.Account, target); err != nil {
		return label + " is unavailable for this account."
	}
	source := handoffSource(r.Account, title)
	if strings.TrimSpace(source.Text) == "" {
		return "I couldn't find that note or message in your account."
	}
	background := ClientContext{Messages: []ContextMessage{source}}
	if background.validateMessages() != nil {
		return "That reference is too long. Choose a shorter brief."
	}
	ref := fmt.Sprintf("%s:%x", target, sha256.Sum256([]byte(r.On+"\x00"+r.MessageRef)))
	id, err := queuePrompt(r.Account, "", objective, ref, target, "", background)
	if err != nil {
		return "I couldn't confirm the handoff. Check your conversations before retrying."
	}
	return "Sent the task and selected reference to [" + label + "](" + Path(r.Account, target) + "?session=" + url.QueryEscape(id) + ")."
}
