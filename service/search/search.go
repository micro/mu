// SPDX-License-Identifier: AGPL-3.0-only

// Package search composes the existing local service stores. It owns neither
// indexing nor private records, and never calls a model or an upstream API.
package search

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"unicode/utf8"

	"mu/internal/app"
	"mu/internal/contacts"
	"mu/internal/data"
	"mu/internal/notes"
	"mu/internal/service"
	"mu/internal/thread"
	"mu/service/apps"
	"mu/service/docs"
	"mu/service/events"
	"mu/service/files"
)

type Server struct{}

type FindRequest struct {
	Query string `json:"query" required:"true" description:"Search the workspace for a word or phrase"`
	Kind  string `json:"kind,omitempty" description:"Optional kind: conversation, note, document, file, contact, event, app, service, archive"`
	Limit int    `json:"limit,omitempty" description:"Maximum matches per kind (default 8, maximum 20)"`
}

type Result struct {
	Kind    string `json:"kind" description:"Owning source or record kind"`
	Title   string `json:"title"`
	Preview string `json:"preview,omitempty"`
	URL     string `json:"url,omitempty" description:"Link to the original record or owning service"`
}

type FindResponse struct {
	Results []*Result `json:"results" description:"Matching local records, with source and links"`
}

// Find searches local workspace content and the public Archive. No external
// searches take place, so a private query is never sent to a third party.
// @example {"query":"invoice"}
func (Server) Find(ctx context.Context, req *FindRequest, rsp *FindResponse) error {
	owner := service.AccountFrom(ctx)
	if owner == "" {
		return fmt.Errorf("sign in to search your workspace")
	}
	q := strings.TrimSpace(req.Query)
	if q == "" || utf8.RuneCountInString(q) > 256 {
		return fmt.Errorf("enter a search term of up to 256 characters")
	}
	kind := strings.ToLower(strings.TrimSpace(req.Kind))
	if kind != "" && !validKind(kind) {
		return fmt.Errorf("unknown search kind")
	}
	limit := req.Limit
	if limit <= 0 {
		limit = 8
	}
	if limit > 20 {
		limit = 20
	}
	rsp.Results = find(owner, q, kind, limit)
	return nil
}

var kinds = []struct{ key, label string }{
	{"conversation", "Messages & chats"}, {"note", "Notes"}, {"document", "Docs"},
	{"file", "Files"}, {"contact", "Contacts"}, {"event", "Events"}, {"app", "Apps"},
	{"service", "Services"}, {"archive", "Archive"},
}

func validKind(kind string) bool {
	for _, k := range kinds {
		if k.key == kind {
			return true
		}
	}
	return false
}

func find(owner, q, kind string, limit int) []*Result {
	// No ambient/public fallback for anonymous or malformed private calls.
	if owner == "" || q == "" || limit <= 0 {
		return nil
	}
	out := make([]*Result, 0)
	counts := map[string]int{}
	want := strings.ToLower(q)
	matches := func(parts ...string) bool {
		for _, s := range parts {
			if strings.Contains(strings.ToLower(s), want) {
				return true
			}
		}
		return false
	}
	include := func(k string) bool { return kind == "" || kind == k }
	add := func(k, title, preview, href string) {
		if counts[k] >= limit {
			return
		}
		if title == "" {
			title = "Untitled"
		}
		out = append(out, &Result{Kind: k, Title: short(title, 140), Preview: excerpt(preview, q), URL: href})
		counts[k]++
	}
	if include("conversation") {
		seen := map[string]bool{}
		for _, hit := range thread.Search(owner, q, "", limit*4) {
			if seen[hit.Thread] {
				continue
			}
			seen[hit.Thread] = true
			add("conversation", hit.Subject, hit.Text, "/inbox?id="+url.QueryEscape(hit.Thread))
		}
	}
	if include("note") {
		for _, n := range notes.All(owner) {
			if matches(n.Title, n.Text) {
				add("note", n.Title, n.Text, "/notes?id="+url.QueryEscape(n.ID))
			}
		}
	}
	if include("document") {
		for _, d := range docs.All(owner, q, limit) {
			add("document", d.Title, d.Content, "/docs?id="+url.QueryEscape(d.ID))
		}
	}
	if include("file") {
		for _, f := range files.List(owner) {
			if matches(f.Name, f.Type) {
				add("file", f.Name, f.Type, f.URL)
			}
		}
	}
	if include("contact") {
		for _, c := range contacts.List(owner) {
			if matches(c.Name, c.Email, c.Phone, c.Note) {
				add("contact", c.Name, strings.Join([]string{c.Email, c.Phone, c.Note}, " "), "/contacts")
			}
		}
	}
	if include("event") {
		for _, e := range events.List(owner) {
			if matches(e.Title, e.Note) {
				add("event", e.Title, e.When.Format("2 Jan 2006 15:04")+" "+e.Note, "/events?id="+url.QueryEscape(e.ID))
			}
		}
	}
	if include("app") {
		seen := map[string]bool{}
		for _, list := range [][]*apps.App{apps.OwnedBy(owner), apps.Public()} {
			for _, a := range list {
				if seen[a.Slug] || (a.AuthorID != owner && (!a.Public || a.Unlisted)) {
					continue
				}
				seen[a.Slug] = true
				if matches(a.Name, a.Description, a.Slug, a.Tags) {
					slug := a.Slug
					if a.AuthorID != owner && a.PublicSlug != "" {
						slug = a.PublicSlug
					}
					add("app", a.Name, a.Description, "/apps/"+url.PathEscape(slug))
				}
			}
		}
	}
	if include("service") {
		for _, s := range service.Specs() {
			if s.Page == "" {
				continue
			}
			name := s.Label
			if name == "" {
				name = strings.ToUpper(s.Name[:1]) + s.Name[1:]
			}
			if matches(name, s.Description) {
				add("service", name, s.Description, s.Page)
			}
		}
	}
	if include("archive") {
		// Explicit public-only search, independent of the signed-in account.
		for _, e := range data.Search(q, limit, data.WithKeywordOnly()) {
			if e.Owner != "" {
				continue
			}
			href := ""
			for _, key := range []string{"url", "link"} {
				if raw, ok := e.Metadata[key].(string); ok {
					if safeURL(raw) {
						href = raw
						break
					}
				}
			}
			// Don't add a query to the URL: even a public archive result may have
			// been discovered with a sensitive private query.
			if href == "" {
				href = "/archive?kind=" + url.QueryEscape(e.Type)
			}
			add("archive", e.Title, e.Type+" · "+excerpt(e.Content, q), href)
		}
	}
	return out
}

// Only absolute web or same-origin relative links. Indexed metadata may be user supplied.
func safeURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil {
		return false
	}
	if u.Scheme == "http" || u.Scheme == "https" {
		return u.Host != ""
	}
	return u.Scheme == "" && u.Host == "" && strings.HasPrefix(raw, "/") && !strings.HasPrefix(raw, "//") && !strings.Contains(raw, "\\")
}

func short(s string, n int) string {
	r := []rune(strings.Join(strings.Fields(s), " "))
	if len(r) > n {
		return string(r[:n]) + "…"
	}
	return string(r)
}

func excerpt(body, q string) string {
	body = strings.Join(strings.Fields(body), " ")
	r := []rune(body)
	if len(r) <= 260 {
		return body
	}
	lower := []rune(strings.ToLower(body))
	needle := []rune(strings.ToLower(q))
	// Use rune offsets, not byte offsets, so non-Latin text stays intact.
	at := 0
	if i := strings.Index(string(lower), string(needle)); i >= 0 {
		at = utf8.RuneCountInString(string(lower)[:i])
	}
	if at > 60 {
		at -= 60
	} else {
		at = 0
	}
	if at >= len(r) {
		at = 0
	}
	end := at + 260
	if end > len(r) {
		end = len(r)
	}
	s := string(r[at:end])
	if at > 0 {
		s = "…" + s
	}
	if end < len(r) {
		s += "…"
	}
	return s
}

func Load() {
	if err := service.Register(Spec); err != nil {
		app.Log("search", "service register failed: %v", err)
	}
}

var Spec = service.Spec{
	Name: "search", Handler: new(Server), Description: "Search your workspace and collected public content", Page: "/search", Icon: "search.svg", Scoped: true,
	Endpoints: map[string]service.Endpoint{
		"Find": {Doc: "Search messages, chats, notes, documents, file names, contacts, events, apps, services and the public archive together. Searches local content only; use web_search for current information on the internet."},
	},
}
