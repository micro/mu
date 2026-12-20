package blog

import (
	"context"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/flag"
	"mu/internal/origin"
)

// discoverable is the same public audience as the blog catalogue. A share
// link, owner credential or admin permission never widens this projection.
func discoverable(p *Post) bool {
	return p != nil && p.ID != "" && !p.Private && !flag.IsHidden("post", p.ID) && !auth.IsBanned(p.AuthorID) && (p.AuthorID == "" || !auth.IsNewAccount(p.AuthorID))
}

func postURL(base, id string) string { return base + "/blog/post?id=" + url.QueryEscape(id) }

// PublicEntry is metadata for discovery, not a serialized storage record.
// It deliberately omits content, share keys, comments and internal identities.
type PublicEntry struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Author    string    `json:"author"`
	AuthorURL string    `json:"author_url,omitempty"`
	URL       string    `json:"url"`
	Excerpt   string    `json:"excerpt,omitempty"`
	Tags      string    `json:"tags,omitempty"`
	Published time.Time `json:"published"`
	Updated   time.Time `json:"updated"`
}

func publicEntry(p *Post, base string, excerpt bool) PublicEntry {
	e := PublicEntry{ID: p.ID, Title: p.Title, Author: p.Author, URL: postURL(base, p.ID), Tags: p.Tags, Published: p.CreatedAt, Updated: p.UpdatedAt}
	if e.Updated.IsZero() {
		e.Updated = p.CreatedAt
	}
	if p.AuthorID != "" {
		if _, err := auth.GetAccount(p.AuthorID); err == nil {
			e.AuthorURL = base + "/@" + url.PathEscape(p.AuthorID)
		}
	}
	if excerpt {
		e.Excerpt = Excerpt(p.Content)
	}
	return e
}

// PublicEntries lists current public metadata, newest publication first. A
// blank query selects recent publications. Filter before limiting or copying.
func PublicEntries(base, query string, limit int, excerpts bool) []PublicEntry {
	if limit <= 0 {
		return nil
	}
	words := strings.Fields(strings.ToLower(query))
	mutex.RLock()
	defer mutex.RUnlock()
	var matches []*Post
	for _, p := range posts {
		if !discoverable(p) {
			continue
		}
		if len(words) > 0 {
			haystack := strings.ToLower(p.Title + " " + p.Author + " " + p.Tags + " " + p.Content)
			found := true
			for _, word := range words {
				if !strings.Contains(haystack, word) {
					found = false
					break
				}
			}
			if !found {
				continue
			}
		}
		matches = append(matches, p)
	}
	sort.Slice(matches, func(i, j int) bool {
		if matches[i].CreatedAt.Equal(matches[j].CreatedAt) {
			return matches[i].ID < matches[j].ID
		}
		return matches[i].CreatedAt.After(matches[j].CreatedAt)
	})
	if len(matches) > limit {
		matches = matches[:limit]
	}
	entries := make([]PublicEntry, 0, len(matches))
	for _, p := range matches {
		entries = append(entries, publicEntry(p, base, excerpts))
	}
	return entries
}

type SearchRequest struct {
	Query string `json:"query" required:"true" description:"Search public posts by words in their title, author, tags or content"`
	Limit int    `json:"limit" description:"Maximum results (default 10, max 50)"`
}

type SearchResponse struct {
	Posts []PublicEntry `json:"posts"`
}

// Search returns public article metadata and citation URLs, never private posts.
// @example {"query":"open protocols","limit":5}
func (Server) Search(_ context.Context, req *SearchRequest, rsp *SearchResponse) error {
	query := strings.TrimSpace(req.Query)
	if query == "" || len(query) > 256 {
		return fmt.Errorf("query must contain 1–256 bytes")
	}
	limit := req.Limit
	if limit <= 0 {
		limit = 10
	}
	if limit > 50 {
		limit = 50
	}
	rsp.Posts = PublicEntries(origin.Self(), query, limit, true)
	return nil
}

func articleMetadata(p *Post, base, title string) *app.DiscoveryMetadata {
	e := publicEntry(p, base, true)
	author := map[string]any{"@type": "Person", "name": e.Author}
	if e.AuthorURL != "" {
		author["url"] = e.AuthorURL
	}
	article := map[string]any{"@context": "https://schema.org", "@type": "BlogPosting", "headline": title, "description": e.Excerpt, "url": e.URL, "mainEntityOfPage": e.URL, "author": author, "datePublished": e.Published.UTC().Format(time.RFC3339), "dateModified": e.Updated.UTC().Format(time.RFC3339), "isAccessibleForFree": true}
	return &app.DiscoveryMetadata{Canonical: e.URL, Title: title, Description: e.Excerpt, Type: "article", Feed: base + "/blog/rss.xml", StructuredData: article}
}
