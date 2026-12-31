package home

import (
	"mu/internal/quota"
	"mu/service/news"
	"mu/service/video"
	"strings"
	"testing"
	"time"
)

func TestGuestServiceShortcuts(t *testing.T) {
	oldEnabled := quota.Enabled
	t.Cleanup(func() { quota.Enabled = oldEnabled })
	for _, tc := range []struct {
		name, key        string
		metered, weather bool
	}{
		{"free provider", "", true, true},
		{"unmetered instance", "test-key", false, true},
		{"metered provider", "test-key", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("GOOGLE_API_KEY", tc.key)
			quota.Enabled = func() bool { return tc.metered }
			body := guestServicesHTML()
			for _, path := range []string{"/news", "/video", "/web", "/markets", "/social", "/islam", "/maps", "/services"} {
				if !strings.Contains(body, `href="`+path+`"`) {
					t.Errorf("missing public shortcut %s", path)
				}
			}
			if strings.Count(body, "<a ") != 9 { // Eight shortcuts plus the directory link.
				t.Fatal("expected eight public services and one directory link")
			}
			paths := []string{"/islam", "/maps", "/markets", "/news", "/social", "/video"}
			if tc.weather {
				paths = append(paths, "/weather")
			} else {
				paths = append([]string{"/blog"}, paths...)
			}
			paths = append(paths, "/web")
			last := -1
			for _, path := range paths {
				pos := strings.Index(body, `href="`+path+`"`)
				if pos <= last {
					t.Errorf("service shortcut %s missing or out of alphabetical order", path)
				}
				last = pos
			}
			if strings.Contains(body, `href="/weather"`) != tc.weather {
				t.Fatalf("wrong guest Weather shortcut for %s", tc.name)
			}
			if strings.Contains(body, "Choose a location") {
				t.Fatal("guest services must not show an empty weather card")
			}
		})
	}
}

func TestGuestFeedContent(t *testing.T) {
	now := time.Now()
	posts := []*news.Post{
		nil,
		{Title: "Unsafe link", URL: "javascript:alert(1)", Category: "Invalid", PostedAt: now.Add(-time.Minute)},
		{Title: "Crypto lead", URL: "https://www.coindesk.com/lead", Category: "Crypto", PostedAt: now.Add(-time.Hour)},
		{Title: "Crypto second", URL: "https://coindesk.com/second", Category: "Crypto", PostedAt: now.Add(-2 * time.Hour)},
		{Title: "Crypto third", URL: "https://coindesk.com/third", Category: "Crypto", PostedAt: now.Add(-3 * time.Hour)},
		{Title: "Crypto fourth", URL: "https://coindesk.com/fourth", Category: "Crypto", PostedAt: now.Add(-4 * time.Hour)},
		{Title: "<b>Headline</b>", ID: "a&b", URL: "https://example.com/story", Category: "World", PostedAt: now.Add(-30 * time.Minute)},
		{Title: "Tech lead", URL: "https://tech.example/story", Category: "Tech", PostedAt: now.Add(-3 * time.Hour)},
		{Title: "UK lead", URL: "https://uk.example/story", Category: "UK", PostedAt: now.Add(-2 * time.Hour)},
		{Title: "Old headline", URL: "https://old.example/news", Category: "Politics", PostedAt: now.Add(-48 * time.Hour)},
		{Title: "Undated headline", URL: "https://unknown.example/news", Category: "Finance"},
		{Title: "Future headline", URL: "https://future.example/news", Category: "Dev", PostedAt: now.Add(time.Hour)},
	}
	body := guestNewsHTML(posts)
	if strings.Count(body, `class="collection-item"`) != 4 || !strings.Contains(body, `href="/news?id=a%26b"`) || !strings.Contains(body, "&lt;b&gt;Headline&lt;/b&gt;") || !strings.Contains(body, "example.com") {
		t.Fatalf("invalid public news preview: %s", body)
	}
	for _, excluded := range []string{"Unsafe link", "Crypto second", "Crypto third", "Crypto fourth", "Old headline", "Undated headline", "Future headline"} {
		if strings.Contains(body, excluded) {
			t.Fatalf("unbalanced or stale news preview: %s", body)
		}
	}
	for _, included := range []string{"Crypto lead", "Tech lead", "UK lead"} {
		if !strings.Contains(body, included) {
			t.Fatalf("missing %s: %s", included, body)
		}
	}
	body = guestVideoHTML([]*video.Result{nil, {ID: "invalid", Title: "Invalid video"}, {ID: "abcdefghijk", Title: "<b>Video</b>", Channel: "<channel>"}})
	if !strings.Contains(body, `href="/video?id=abcdefghijk"`) || !strings.Contains(body, `src="/video/thumb?id=abcdefghijk"`) || !strings.Contains(body, "&lt;b&gt;Video&lt;/b&gt;") || strings.Contains(body, "Invalid video") || strings.Contains(body, "<channel>") {
		t.Fatalf("invalid public video preview: %s", body)
	}
	if guestFeedCard("video", "Video", "/video", " ") != "" {
		t.Fatal("empty previews must be omitted")
	}
}
