package server

import (
	"encoding/xml"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"mu/service/blog"
)

func TestPublicSitemapAndRSS(t *testing.T) {
	base := "https://public.example"
	entries := []blog.PublicEntry{{ID: "a&b", Title: "Original & independent", URL: base + "/blog/post?id=a%26b", AuthorURL: base + "/@writer", Excerpt: "Useful discoveries <here>", Published: time.Now(), Updated: time.Now()}}
	doc := publicSitemap(base, entries, nil)
	raw, err := xml.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	var sitemap sitemapDocument
	if err := xml.Unmarshal(raw, &sitemap); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{base + "/blog/post?id=a%26b", base + "/@writer"} {
		if !strings.Contains(string(raw), path) {
			t.Fatal("missing sitemap URL", path)
		}
	}
	if strings.Contains(string(raw), "/account") || strings.Contains(string(raw), "/admin") {
		t.Fatal("private destinations indexed")
	}
	feed := publicRSS(base, entries)
	raw, err = xml.Marshal(feed)
	if err != nil {
		t.Fatal(err)
	}
	var parsed rssFeed
	if err := xml.Unmarshal(raw, &parsed); err != nil {
		t.Fatal(err)
	}
	if len(parsed.Channel.Items) != 1 || parsed.Channel.Items[0].Title != entries[0].Title || parsed.Channel.Items[0].Description != entries[0].Excerpt {
		t.Fatal("bad RSS projection")
	}
	t.Setenv("MU_DOMAIN", "public.example")
	w := httptest.NewRecorder()
	sitemapHandler(w, httptest.NewRequest("GET", base+"/sitemap.xml", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), base+"/blog") {
		t.Fatal("sitemap unavailable", w.Code)
	}
	w = httptest.NewRecorder()
	blogRSSHandler(w, httptest.NewRequest("GET", base+"/blog/rss.xml", nil))
	if w.Code != 200 || !strings.Contains(w.Header().Get("Content-Type"), "application/rss+xml") {
		t.Fatal("RSS unavailable", w.Code)
	}
	w = httptest.NewRecorder()
	sitemapHandler(w, httptest.NewRequest("HEAD", base+"/sitemap.xml", nil))
	if w.Code != 200 || w.Body.Len() != 0 {
		t.Fatal("invalid HEAD response")
	}
	w = httptest.NewRecorder()
	blogRSSHandler(w, httptest.NewRequest("POST", base+"/blog/rss.xml", nil))
	if w.Code != 405 {
		t.Fatal("write accepted", w.Code)
	}
}
