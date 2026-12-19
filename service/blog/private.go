package blog

import (
	"fmt"
	"html"
	"net/url"
	"sort"
	"strings"
	"time"

	"mu/internal/auth"
	"mu/internal/flag"
)

func (p *Post) isDraft() bool {
	// Older scheduled readings were saved before publication and privacy were
	// separate. Recognise their stable identity without changing user drafts.
	reading := strings.HasPrefix(p.ID, "reading-") && (p.Tags == "evening-reading" || hasTag(p.Tags, "Research"))
	return p.Private && !p.Published && !reading
}

func postView(p *Post) string {
	if p.Private && !p.isDraft() {
		return "reading"
	}
	view := publication(p.Editorial, p.Community)
	if view == "editorial" {
		if generatedPost(p) {
			return "reading"
		}
		return "announcements"
	}
	return view
}

// privatePostItems is called with mutex held. Its output belongs only to the
// signed-in owner; it must never enter the public render or snapshot caches.
func privatePostItems(owner string) []listItem {
	var items []listItem
	if owner == "" {
		return items
	}
	for _, p := range posts {
		if !p.Private || p.AuthorID != owner || p.isDraft() {
			continue
		}
		body := fmt.Sprintf(`<article class="editorial-entry"><div class="metadata-row"><span>Private</span><time datetime="%s">%s</time></div><h2><a href="/blog/post?id=%s">%s</a></h2><p>%s</p><div class="metadata-row">%s</div></article>`, p.CreatedAt.Format(time.RFC3339), p.CreatedAt.Format("2 January 2006"), url.QueryEscape(p.ID), html.EscapeString(p.Title), previewText(p.Content), formatTags(p.Tags))
		at := p.UpdatedAt
		if at.IsZero() {
			at = p.CreatedAt
		}
		items = append(items, listItem{At: at, View: postView(p), ID: p.ID, AuthorID: p.AuthorID, HTML: body, Tags: p.Tags, Search: strings.ToLower(p.Title + " " + p.Content + " " + p.Tags + " " + p.Author)})
	}
	return items
}

// PrivatePreview adds the owner's latest completed reading to their Home feed.
func PrivatePreview(owner string) string {
	mutex.RLock()
	defer mutex.RUnlock()
	if owner == "" {
		return ""
	}
	for _, p := range posts {
		if p.Private && p.AuthorID == owner && !p.isDraft() {
			return previewPost(p)
		}
	}
	return ""
}

// Older generated readings stored the schedule topic instead of the essay title.
// Upgrade only legacy readings and preserve explicit edits and publication state.
func repairReading(p *Post) {
	if !strings.HasPrefix(p.ID, "reading-") || p.Tags != "evening-reading" {
		return
	}
	p.Tags = "Research"
	if !p.UpdatedAt.IsZero() {
		return
	}
	for _, line := range strings.Split(p.Content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "# ") {
			if title := strings.TrimSpace(strings.TrimPrefix(line, "# ")); title != "" {
				p.Title = title
			}
		}
		break
	}
}

func hasTag(tags, selected string) bool {
	if selected == "" {
		return true
	}
	for _, tag := range strings.Split(tags, ",") {
		if strings.EqualFold(strings.TrimSpace(tag), selected) {
			return true
		}
	}
	return false
}

// LatestPreview returns one newest published post visible to the owner.
// Select by creation time so editing an old reading does not displace new posts.
func LatestPreview(owner string) string {
	if p := LatestFor(owner); p != nil {
		return previewPost(p)
	}
	return ""
}

// LatestFor returns a snapshot of the latest post visible in this owner's feed.
func LatestFor(owner string) *Post {
	mutex.RLock()
	defer mutex.RUnlock()
	var latest *Post
	for _, p := range posts {
		if p.isDraft() || flag.IsHidden("post", p.ID) || auth.IsBanned(p.AuthorID) {
			continue
		}
		if p.Private {
			if owner == "" || p.AuthorID != owner {
				continue
			}
		} else if p.AuthorID != "" && auth.IsNewAccount(p.AuthorID) {
			continue
		}
		if latest == nil || p.CreatedAt.After(latest.CreatedAt) {
			latest = p
		}
	}
	if latest == nil {
		return nil
	}
	post := *latest
	return &post
}

// RecentPublic snapshots up to limit public posts created during the given
// window. Editorial agents must not get private readings or suppressed posts.
func RecentPublic(since time.Time, limit int) []*Post {
	return publicByAuthor("", since, limit)
}

// AuthorPreview is a public projection, never the owner’s private readings or drafts.
func AuthorPreview(owner string) string {
	if owner == "" {
		return ""
	}
	var b strings.Builder
	for _, p := range publicByAuthor(owner, time.Time{}, 5) {
		b.WriteString(previewPost(p))
	}
	return b.String()
}

func publicByAuthor(owner string, since time.Time, limit int) []*Post {
	if limit <= 0 {
		return nil
	}
	mutex.RLock()
	defer mutex.RUnlock()
	var result []*Post
	for _, p := range posts {
		if p == nil || (owner != "" && p.AuthorID != owner) || p.Private || p.CreatedAt.Before(since) || flag.IsHidden("post", p.ID) || auth.IsBanned(p.AuthorID) || (p.AuthorID != "" && auth.IsNewAccount(p.AuthorID)) {
			continue
		}
		copy := *p
		copy.Comments = nil
		result = append(result, &copy)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].CreatedAt.After(result[j].CreatedAt) })
	if len(result) > limit {
		result = result[:limit]
	}
	return result
}
