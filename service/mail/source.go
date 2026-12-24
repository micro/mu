package mail

import (
	"context"
	"fmt"
	"mu/internal/service"
)

// Source resolves only the caller's own stored correspondence.
func (Server) Source(ctx context.Context, req *service.SourceRequest, rsp *service.SourceResponse) error {
	owner := service.AccountFrom(ctx)
	if owner == "" {
		return fmt.Errorf("sign in to read mail")
	}
	mutex.RLock()
	original := byID[req.ID]
	if original == nil || original.Spam || (original.ToID != owner && !sentBy(original, owner)) {
		mutex.RUnlock()
		return nil
	}
	copied := *original
	m := &copied
	conv := m.MessageID
	if root := byID[m.ThreadID]; root != nil && !root.Spam && root.MessageID != "" && (root.ToID == owner || sentBy(root, owner)) {
		conv = root.MessageID
	}
	mutex.RUnlock()
	rendered := Rendered(m)
	text := stripHTMLTags(m.Body)
	if declaredHTML(m.RawHeaders) || looksLikeHTML(m.Body) {
		text = stripHTMLTags(rendered)
	}
	if text == "" && m.AttachmentName != "" {
		text = "(attached: " + m.AttachmentName + ")"
	}
	if conv == "" {
		conv = m.ThreadID
	}
	rsp.Item = &service.SourceMessage{ID: m.ID, Ref: m.MessageID, Conversation: conv, Subject: m.Subject, Text: text, HTML: rendered, From: m.FromID, To: deliveredTo(owner, m.Tag), At: m.CreatedAt}
	rsp.Item.Facts = map[string]interface{}{"from_name": m.From}
	rsp.Item.InReplyTo, rsp.Item.References = m.InReplyTo, m.References
	if m.ToID != owner && m.To != "" {
		rsp.Item.To = m.To
	}
	if a := m.Arrival; a != nil {
		rsp.Item.To = a.To
		rsp.Item.InReplyTo, rsp.Item.References = a.InReplyTo, a.References
		rsp.Item.Facts = map[string]interface{}{"shared": a.Shared, "tag": m.Tag, "authenticated": a.Authenticated, "owned": a.Owned, "machine": a.Machine, "others": a.Others, "to_agent": a.ToAgent, "from_name": m.From, "attachment": m.AttachmentName}
	}
	return nil
}

func (Server) Sources(ctx context.Context, req *service.SourcesRequest, rsp *service.SourcesResponse) error {
	owner := service.AccountFrom(ctx)
	if owner == "" {
		return fmt.Errorf("sign in to read mail")
	}
	mutex.RLock()
	defer mutex.RUnlock()
	var ids []string
	for _, m := range messages {
		if m.ToID == owner && !m.Spam {
			ids = append(ids, m.ID)
		}
	}
	start, end := service.PageRange(len(ids), req.Offset, req.Limit)
	rsp.IDs = ids[start:end]
	if end < len(ids) {
		rsp.Next = end
	}
	return nil
}
