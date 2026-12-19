package search

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"mu/internal/auth"
	"mu/internal/contacts"
	"mu/internal/data"
	"mu/internal/notes"
	"mu/internal/service"
	"mu/internal/thread"
	"mu/service/docs"
)

func TestFindScopesAndComposes(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	owner, other := "search_owner", "search_other"
	notes.Add(owner, "Unique invoice", "mine")
	notes.Add(other, "Unique invoice", "their private note")
	ctx := service.WithAccount(context.Background(), owner)
	var doc docs.WriteResponse
	if err := (docs.Server{}).Write(ctx, &docs.WriteRequest{Title: "Unique invoice contract", Content: "my contract"}, &doc); err != nil {
		t.Fatal(err)
	}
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
	var rsp FindResponse
	if err := (Server{}).Find(ctx, &FindRequest{Query: "Unique invoice"}, &rsp); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, r := range rsp.Results {
		seen[r.Kind] = true
		if strings.Contains(r.Preview, "their private") || strings.Contains(r.Preview, "foreign secret") || strings.Contains(r.Preview, "private archive secret") {
			t.Fatalf("foreign result: %+v", r)
		}
	}
	for _, kind := range []string{"note", "document", "contact", "conversation", "archive"} {
		if !seen[kind] {
			t.Errorf("missing %s: %+v", kind, rsp.Results)
		}
	}
	var filtered FindResponse
	if err := (Server{}).Find(ctx, &FindRequest{Query: "Unique invoice", Kind: "note", Limit: 1}, &filtered); err != nil || len(filtered.Results) != 1 || filtered.Results[0].Kind != "note" {
		t.Fatalf("filtered %+v %v", filtered, err)
	}
	if err := (Server{}).Find(context.Background(), &FindRequest{Query: "Unique invoice"}, &rsp); err == nil {
		t.Fatal("anonymous search permitted")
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
	old := httptest.NewRecorder()
	Handler(old, httptest.NewRequest("GET", "/search?q=legacy", nil))
	if old.Header().Get("Location") != "/web?q=legacy" {
		t.Fatal("legacy web link broken")
	}
	if safeURL("javascript:alert(1)") || safeURL("//evil.example") || safeURL("/\\evil.example") {
		t.Fatal("unsafe link accepted")
	}
}
