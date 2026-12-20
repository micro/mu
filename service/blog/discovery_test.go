package blog

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"mu/internal/auth"
	"mu/internal/service"
)

func TestDiscoveryPublicProjectionAndRead(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("MU_DOMAIN", "example.test")
	now := time.Now()
	for _, a := range []*auth.Account{{ID: "discover-author", Name: "Public Writer", Created: now.Add(-48 * time.Hour)}, {ID: "discover-other", Name: "Other", Created: now.Add(-48 * time.Hour)}, {ID: "discover-banned", Banned: true, Created: now.Add(-48 * time.Hour)}, {ID: "discover-new", Created: now}} {
		auth.SetAccountForTest(a)
		t.Cleanup(func() { auth.RemoveAccountForTest(a.ID) })
	}
	records := []*Post{
		{ID: "public&record", AuthorID: "discover-author", Author: "Public Writer", Title: "Protocols and commerce", Content: "Useful original research about open protocols.", CreatedAt: now.Add(-time.Hour)},
		{ID: "private", AuthorID: "discover-other", Title: "Protocols secret draft", Content: "Secret body", Private: true, ShareKey: "secret-token", CreatedAt: now},
		{ID: "hidden", AuthorID: "discover-other", Title: "Protocols hidden post", Content: "Hidden body", CreatedAt: now},
		{ID: "banned", AuthorID: "discover-banned", Title: "Protocols banned post", CreatedAt: now},
		{ID: "new", AuthorID: "discover-new", Title: "Protocols untrusted post", CreatedAt: now},
	}
	mutex.Lock()
	oldPosts, oldMap := posts, postsMap
	posts = records
	postsMap = map[string]*Post{}
	for _, p := range records {
		postsMap[p.ID] = p
	}
	mutex.Unlock()
	t.Cleanup(func() { mutex.Lock(); posts, postsMap = oldPosts, oldMap; mutex.Unlock() })
	item, ok := ModerationPublication("post", "hidden")
	if !ok {
		t.Fatal("missing public reference")
	}
	if hidden, _, err := ModerationHide(item, "OPERATOR_REVIEW"); err != nil || !hidden {
		t.Fatal(hidden, err)
	}
	t.Cleanup(func() { _, _, _ = ModerationRestore(item) })
	for _, ctx := range []context.Context{context.Background(), service.WithAccount(context.Background(), "discover-other")} {
		var rsp SearchResponse
		if err := (Server{}).Search(ctx, &SearchRequest{Query: "PROTOCOLS"}, &rsp); err != nil {
			t.Fatal(err)
		}
		if len(rsp.Posts) != 1 || rsp.Posts[0].ID != records[0].ID || rsp.Posts[0].URL != "https://example.test/blog/post?id=public%26record" {
			t.Fatalf("wrong results: %#v", rsp)
		}
		encoded, _ := json.Marshal(rsp)
		if strings.Contains(string(encoded), "secret") || strings.Contains(string(encoded), "share_key") {
			t.Fatal("secret leaked", string(encoded))
		}
	}
	var result ReadResponse
	if err := (Server{}).Read(context.Background(), &ReadRequest{Title: "Protocols"}, &result); err != nil || !strings.Contains(result.Text, "public%26record") {
		t.Fatalf("public title resolution failed: %v %s", err, result.Text)
	}
	for _, id := range []string{"private", "hidden", "new", "banned"} {
		if err := (Server{}).Read(context.Background(), &ReadRequest{ID: id}, &result); err == nil {
			t.Fatal("guest read", id)
		}
	}
	if err := (Server{}).Read(service.WithAccount(context.Background(), "discover-other"), &ReadRequest{ID: "private"}, &result); err != nil {
		t.Fatal("owner read lost", err)
	}
	if err := (Server{}).Read(service.WithAccount(context.Background(), "discover-author"), &ReadRequest{Title: "Protocols secret"}, &result); err == nil {
		t.Fatal("foreign title read")
	}
	if strings.Contains(RecentText(10), "hidden post") || strings.Contains(RecentText(10), "banned post") {
		t.Fatal("list disagrees with discovery")
	}
	w := httptest.NewRecorder()
	PostHandler(w, httptest.NewRequest("GET", "https://example.test/blog/post?id=public%26record", nil))
	for _, marker := range []string{`rel="canonical" href="https://example.test/blog/post?id=public%26record"`, `application/ld+json`, `"@type":"BlogPosting"`, `/blog/rss.xml`} {
		if !strings.Contains(w.Body.String(), marker) {
			t.Fatalf("missing metadata %q", marker)
		}
	}
	w = httptest.NewRecorder()
	PostHandler(w, httptest.NewRequest("GET", "https://example.test/blog/post?id=private&share=secret-token", nil))
	if w.Code != 200 || !strings.Contains(w.Header().Get("X-Robots-Tag"), "noindex") || strings.Contains(w.Body.String(), "application/ld+json") || strings.Contains(w.Body.String(), `rel="canonical"`) {
		t.Fatal("private share indexable", w.Code, w.Header())
	}
}
