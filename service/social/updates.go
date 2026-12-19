package social

import (
	"fmt"
	"html"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/flag"
)

// UpdatesPreview shows at most two native status updates. Imported breaking
// stories and replies are not status updates; the news feed already covers news.
func UpdatesPreview() string {
	return updatesPreview(Threads())
}

func updatesPreview(posts []*Message) string {
	var b strings.Builder
	n := 0
	for _, m := range posts {
		if !visibleMessage(m) || m.ReplyTo != "" || m.AuthorID == "" || m.AuthorID == "_system" || auth.IsNewAccount(m.AuthorID) || flag.Profane(m.Content) {
			continue
		}
		name := m.Author
		if name == "" {
			name = m.AuthorID
		}
		fmt.Fprintf(&b, `<article class="preview-entry"><div class="metadata-row"><strong><a href="/social/thread?id=%s">%s</a></strong><span>%s</span></div><p class="breakable">%s</p></article>`, url.QueryEscape(m.ID), html.EscapeString(name), html.EscapeString(app.TimeAgo(m.PostedAt)), html.EscapeString(m.Content))
		n++
		if n == 2 {
			break
		}
	}
	return b.String()
}

// publishUpdate is shared by the web composer and caller-scoped agent tool.
// The caller's entry point enforces posting permissions and rate limits.
func publishUpdate(authorID, author, content string) (*Message, error) {
	content = strings.TrimSpace(content)
	if content == "" {
		return nil, fmt.Errorf("Content is required")
	}
	if utf8.RuneCountInString(content) > 500 {
		return nil, fmt.Errorf("Updates must be 500 characters or less")
	}
	if author == "" {
		author = authorID
	}
	p := &Message{ID: fmt.Sprintf("%d", time.Now().UnixNano()), Author: author, AuthorID: authorID, Content: content, PostedAt: time.Now()}
	addMessage(p)
	return p, nil
}
