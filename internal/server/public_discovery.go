package server

import (
	"encoding/xml"
	"net/http"
	"net/url"
	"time"

	"mu/internal/origin"
	"mu/service/apps"
	"mu/service/blog"
)

type sitemapURL struct {
	Loc     string `xml:"loc"`
	LastMod string `xml:"lastmod,omitempty"`
}

type sitemapDocument struct {
	XMLName   xml.Name     `xml:"urlset"`
	Namespace string       `xml:"xmlns,attr"`
	URLs      []sitemapURL `xml:"url"`
}

func discoveryXML(w http.ResponseWriter, r *http.Request, contentType string, doc any) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	// Visibility may change or a moderator may take down a publication. Never
	// serve a stale cached list of URLs or previews after that change.
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write([]byte(xml.Header))
	_ = xml.NewEncoder(w).Encode(doc)
}

func sitemapHandler(w http.ResponseWriter, r *http.Request) {
	base := origin.URL(r)
	discoveryXML(w, r, "application/xml; charset=utf-8", publicSitemap(base, blog.PublicEntries(base, "", 40000, false), apps.Public()))
}

func publicSitemap(base string, entries []blog.PublicEntry, publicApps []*apps.App) sitemapDocument {
	doc := sitemapDocument{Namespace: "http://www.sitemaps.org/schemas/sitemap/0.9"}
	seen := map[string]bool{}
	add := func(loc string, updated time.Time) {
		if loc == "" || seen[loc] || len(doc.URLs) >= 50000 {
			return
		}
		seen[loc] = true
		item := sitemapURL{Loc: loc}
		if !updated.IsZero() {
			item.LastMod = updated.UTC().Format(time.RFC3339)
		}
		doc.URLs = append(doc.URLs, item)
	}
	for _, path := range []string{"/", "/blog", "/apps", "/social", "/about", "/pricing", "/developers", "/x402", "/privacy"} {
		add(base+path, time.Time{})
	}
	// Stay within the XML sitemap protocol limit, most recent articles first.
	for _, e := range entries {
		add(e.URL, e.Updated)
		add(e.AuthorURL, time.Time{})
	}
	for _, a := range publicApps {
		add(base+"/apps/"+url.PathEscape(a.Slug), a.UpdatedAt)
	}
	return doc
}

type rssFeed struct {
	XMLName xml.Name   `xml:"rss"`
	Version string     `xml:"version,attr"`
	Channel rssChannel `xml:"channel"`
}
type rssChannel struct {
	Title       string    `xml:"title"`
	Link        string    `xml:"link"`
	Description string    `xml:"description"`
	Items       []rssItem `xml:"item"`
}
type rssItem struct {
	Title       string `xml:"title"`
	Link        string `xml:"link"`
	GUID        string `xml:"guid"`
	Description string `xml:"description"`
	Published   string `xml:"pubDate"`
}

func blogRSSHandler(w http.ResponseWriter, r *http.Request) {
	base := origin.URL(r)
	discoveryXML(w, r, "application/rss+xml; charset=utf-8", publicRSS(base, blog.PublicEntries(base, "", 50, true)))
}

func publicRSS(base string, entries []blog.PublicEntry) rssFeed {
	feed := rssFeed{Version: "2.0", Channel: rssChannel{Title: "Micro Blog", Link: base + "/blog", Description: "Public articles and commentary from this Micro instance."}}
	for _, e := range entries {
		feed.Channel.Items = append(feed.Channel.Items, rssItem{Title: e.Title, Link: e.URL, GUID: e.URL, Description: e.Excerpt, Published: e.Published.UTC().Format(time.RFC1123Z)})
	}
	return feed
}
