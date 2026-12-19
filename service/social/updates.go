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
	return nativePreview(posts, "", 2)
}

// AuthorPreview projects only the account's public, visible native updates.
func AuthorPreview(owner string) string {
	if owner == "" {
		return ""
	}
	return nativePreview(Threads(), owner, 5)
}

func nativeUpdate(m *Message) bool {
	return visibleMessage(m) && m.ReplyTo == "" && m.AuthorID != "" && m.AuthorID != "_system" && !auth.IsNewAccount(m.AuthorID) && !flag.Profane(m.Content)
}

func nativePreview(posts []*Message, owner string, limit int) string {
	var b strings.Builder
	n := 0
	for _, m := range posts {
		if !nativeUpdate(m) || (owner != "" && m.AuthorID != owner) {
			continue
		}
		fmt.Fprintf(&b, `<article class="preview-entry"><div class="metadata-row"><strong>%s</strong><a href="/social/thread?id=%s">%s</a></div><p class="breakable">%s</p></article>`, authorLink(m.AuthorID, m.Author), url.QueryEscape(m.ID), html.EscapeString(app.TimeAgo(m.PostedAt)), linkifyURLs(html.EscapeString(m.Content)))
		n++
		if n == limit {
			break
		}
	}
	return b.String()
}

// authorLink points local authors at their canonical person page; imported
// categories and remote identities without a local account remain plain text.
func authorLink(id, name string) string {
	if name == "" {
		name = id
	}
	label := html.EscapeString(name)
	if id == "" || id == "_system" {
		return label
	}
	if _, err := auth.GetAccount(id); err != nil {
		return label
	}
	return `<a href="/@` + url.PathEscape(id) + `">` + label + `</a>`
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
	if err := addMessage(p); err != nil {
		return nil, err
	}
	return p, nil
}
