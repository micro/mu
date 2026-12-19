package search

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"mu/internal/auth"
	"mu/internal/contacts"
	"mu/internal/data"
	"mu/internal/notes"
	"mu/internal/service"
	"mu/internal/thread"
)

func TestFindScopesAndComposes(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	owner, other := "search_owner", "search_other"
	auth.SetAccountForTest(&auth.Account{ID: owner})
	auth.SetAccountForTest(&auth.Account{ID: other})
	defer auth.RemoveAccountForTest(owner)
	defer auth.RemoveAccountForTest(other)
	notes.Add(owner, "Unique invoice", "mine")
	notes.Add(other, "Unique invoice", "their private note")
	ctx := service.WithAccount(context.Background(), owner)
	if _, err := contacts.Add(owner, "Unique invoice company", "invoice@example.test", "", ""); err != nil {
		t.Fatal(err)
	}
	th := thread.Open(owner, thread.WebClient, "search-test")
	thread.Add(thread.Message{Account: owner, Thread: th.ID, Text: "Unique invoice conversation"})
	foreign := thread.Open(other, thread.WebClient, "search-test")
	thread.Add(thread.Message{Account: other, Thread: foreign.ID, Text: "Unique invoice foreign secret"})
	if err := data.IndexSQLite("search-public-test", "news", "Unique invoice public", "public article", "", map[string]interface{}{"url": "https://example.test/story"}); err != nil {
		t.Fatal(err)
	}
	if err := data.IndexSQLite("search-private-test", "mail", "Unique invoice private", "private archive secret", other, nil); err != nil {
		t.Fatal(err)
	}
	for _, entry := range []struct {
		id, kind, body string
		meta           map[string]interface{}
	}{
		{"search-malformed-note", data.KindNote, "ownerless personal secret", nil},
		{"search-legacy-post", data.KindPost, "unpublished legacy secret", map[string]interface{}{"public": false}},
		{"search-explicit-post", data.KindPost, "published article", map[string]interface{}{"public": true}},
	} {
		if err := data.IndexSQLite(entry.id, entry.kind, "Unique invoice "+entry.body, entry.body, "", entry.meta); err != nil {
			t.Fatal(err)
		}
	}
	var rsp FindResponse
	if err := (Server{}).Find(ctx, &FindRequest{Query: "Unique invoice"}, &rsp); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, r := range rsp.Results {
		seen[r.Kind] = true
		if strings.Contains(r.Preview, "their private") || strings.Contains(r.Preview, "foreign secret") || strings.Contains(r.Preview, "private archive secret") || strings.Contains(r.Preview, "ownerless personal secret") || strings.Contains(r.Preview, "unpublished legacy secret") {
			t.Fatalf("foreign result: %+v", r)
		}
	}
	for _, kind := range []string{"note", "contact", "conversation", "archive"} {
		if !seen[kind] {
			t.Errorf("missing %s: %+v", kind, rsp.Results)
		}
	}
	var filtered FindResponse
	if err := (Server{}).Find(ctx, &FindRequest{Query: "Unique invoice", Kind: "note", Limit: 1}, &filtered); err != nil || len(filtered.Results) != 1 || filtered.Results[0].Kind != "note" {
		t.Fatalf("filtered %+v %v", filtered, err)
	}
	for _, denied := range []context.Context{context.Background(), service.WithRestrictedCaller(ctx), service.WithAccount(context.Background(), "group:other"), service.WithAccount(context.Background(), "wallet:other")} {
		if err := (Server{}).Find(denied, &FindRequest{Query: "Unique invoice"}, &FindResponse{}); err == nil {
			t.Fatal("non-account or restricted search permitted")
		}
	}
	for _, id := range []string{"search-private-test", "search-malformed-note", "search-legacy-post"} {
		if data.ByID(id) != nil {
			t.Fatalf("private index entry returned by id: %s", id)
		}
	}
	ids, err := data.SearchIDPage("Unique invoice", 100, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		if id == "search-private-test" || id == "search-malformed-note" || id == "search-legacy-post" {
			t.Fatalf("private index ID exposed: %s", id)
		}
	}
	for _, entry := range data.ByType(data.KindPost, 100) {
		if entry.ID == "search-legacy-post" {
			t.Fatal("private legacy post listed")
		}
	}
	if data.ByID("search-explicit-post") == nil {
		t.Fatal("explicit public post missing")
	}
}

func TestFindLimitsDistinctConversations(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "search_distinct_conversations"
	auth.SetAccountForTest(&auth.Account{ID: owner})
	defer auth.RemoveAccountForTest(owner)
	base := time.Now().UTC().Add(-time.Hour)
	for i := 0; i < 9; i++ {
		conversation := thread.Open(owner, thread.WebClient, "distinct-"+fmt.Sprint(i))
		thread.Add(thread.Message{Account: owner, Thread: conversation.ID, Text: "needle in conversation", At: base.Add(time.Duration(i) * time.Minute)})
	}
	newest := thread.Open(owner, thread.WebClient, "many-matches")
	for i := 0; i < 40; i++ {
		thread.Add(thread.Message{Account: owner, Thread: newest.ID, Text: "needle repeated", At: base.Add(time.Hour + time.Duration(i)*time.Second)})
	}
	var rsp FindResponse
	ctx := service.WithAccount(context.Background(), owner)
	if err := (Server{}).Find(ctx, &FindRequest{Query: "needle", Kind: "conversation", Limit: 8}, &rsp); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, result := range rsp.Results {
		seen[result.URL] = true
	}
	if len(rsp.Results) != 8 || len(seen) != 8 {
		t.Fatalf("conversation results = %d, distinct = %d: %+v", len(rsp.Results), len(seen), rsp.Results)
	}
}

func TestSearchPagePrivatePost(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "search_web_owner"
	auth.SetAccountForTest(&auth.Account{ID: owner})
	defer auth.RemoveAccountForTest(owner)
	notes.Add(owner, "secret phrase", "owned result")
	sess, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/search", nil)
	r.AddCookie(&http.Cookie{Name: "session", Value: sess.Token})
	w := httptest.NewRecorder()
	Handler(w, r)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `method="POST" action="/search"`) {
		t.Fatalf("search form: %d", w.Code)
	}
	form := url.Values{"q": {"secret phrase"}, "_csrf": {auth.CSRFToken(r)}, "kind": {"note"}}
	post := httptest.NewRequest("POST", "/search", strings.NewReader(form.Encode()))
	post.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	post.AddCookie(&http.Cookie{Name: "session", Value: sess.Token})
	w = httptest.NewRecorder()
	Handler(w, post)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "owned result") || w.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("result: %d %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "?q=secret") {
		t.Fatal("search term in link")
	}
	forged := httptest.NewRequest("POST", "/search", strings.NewReader(form.Encode()))
	forged.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	forged.AddCookie(&http.Cookie{Name: "session", Value: sess.Token})
	forged.Header.Set("Authorization", "Bearer invalid")
	w = httptest.NewRecorder()
	Handler(w, forged)
	if w.Code == 200 || strings.Contains(w.Body.String(), "owned result") {
		t.Fatal("header credentials rescued by session cookie")
	}
	old := httptest.NewRecorder()
	Handler(old, httptest.NewRequest("GET", "/search?q=legacy", nil))
	if old.Header().Get("Location") != "/web?q=legacy" {
		t.Fatal("legacy web link broken")
	}
	if safeURL("javascript:alert(1)") || safeURL("//evil.example") || safeURL("/\\evil.example") {
		t.Fatal("unsafe link accepted")
	}
}
