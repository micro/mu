package mail

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"mu/internal/auth"
	"mu/internal/google"
)

func TestGmailReaderPrivacy(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "gmail-reader-owner"
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true})
	defer auth.RemoveAccountForTest(owner)
	session, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	defer auth.EndSession(session.Token)
	google.Store(owner, "reader@example.com", "test-refresh-token", []string{google.GmailScope})
	// Disconnect locally without making a provider request.
	defer google.Store(owner, "reader@example.com", "test-refresh-token", nil)
	reads, searches := 0, 0
	search := func(ctx context.Context, account, query, page string, limit int) (google.GmailPage, error) {
		searches++
		if account != owner {
			t.Fatalf("wrong account %q", account)
		}
		if query != "" && query != "private words" {
			t.Fatal(query)
		}
		return google.GmailPage{Messages: []google.GmailMessage{{ID: "message1", Subject: "<script>secret</script>", From: "a@example.com", Snippet: "private body must not appear in list"}}, NextPage: "page2"}, nil
	}
	read := func(ctx context.Context, account, id string) (google.GmailMessage, error) {
		reads++
		if account != owner || id != "message1" {
			t.Fatalf("read %q/%q", account, id)
		}
		return google.GmailMessage{Subject: "Private", Text: `<img src="https://tracker.invalid/pixel">`, URL: "javascript:alert(1)"}, nil
	}
	send := func(method, target, body string, signed, csrf bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, target, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if signed {
			r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
		}
		if csrf {
			r.Header.Set("X-CSRF-Token", auth.CSRFToken(r))
		}
		w := httptest.NewRecorder()
		gmailPage(w, r, search, read)
		return w
	}
	w := send("GET", gmailURL, "", false, false)
	if w.Code != 303 || searches != 0 || reads != 0 {
		t.Fatal("anonymous fetch")
	}
	w = send("POST", gmailURL, "q=private+words", true, false)
	if w.Code != 403 || searches != 0 {
		t.Fatal("search without CSRF")
	}
	w = send("GET", gmailURL, "", true, false)
	if w.Code != 200 || searches != 1 || reads != 0 {
		t.Fatalf("list: %d/%d/%d", w.Code, searches, reads)
	}
	if !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
		t.Fatal("mail response is cacheable")
	}
	body := w.Body.String()
	if !strings.Contains(body, "&lt;script&gt;secret&lt;/script&gt;") || strings.Contains(body, "<script>secret") || strings.Contains(body, "private body must") {
		t.Fatal("list content leak or unsafe HTML")
	}
	w = send("GET", gmailURL+"&message=message1&owner=someone-else", "", true, false)
	if w.Code != 200 || reads != 1 || !strings.Contains(w.Body.String(), "&lt;img") || strings.Contains(w.Body.String(), `<img src="https://tracker.invalid`) || strings.Contains(w.Body.String(), "javascript:alert") {
		t.Fatal("unsafe message rendering")
	}
	w = send("POST", gmailURL, url.Values{"q": {"private words"}}.Encode(), true, true)
	if w.Code != 200 || strings.Contains(w.Body.String(), "q=private") || w.Header().Get("Location") != "" {
		t.Fatal("search text put in URL")
	}
	google.Store(owner, "reader@example.com", "test-refresh-token", nil)
	previous := searches
	w = send("GET", gmailURL, "", true, false)
	if searches != previous || reads != 1 || !strings.Contains(w.Body.String(), "without importing") {
		t.Fatal("disconnected access")
	}
}

func TestGmailReaderHidesProviderErrors(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "gmail-reader-errors"
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true})
	defer auth.RemoveAccountForTest(owner)
	session, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	defer auth.EndSession(session.Token)
	google.Store(owner, "reader@example.com", "fake", []string{google.GmailScope})
	defer google.Store(owner, "reader@example.com", "fake", nil)
	r := httptest.NewRequest("GET", gmailURL, nil)
	r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
	w := httptest.NewRecorder()
	gmailPage(w, r, func(context.Context, string, string, string, int) (google.GmailPage, error) {
		return google.GmailPage{}, errors.New("secret provider response")
	}, nil)
	if strings.Contains(w.Body.String(), "secret provider response") || !strings.Contains(w.Body.String(), "Could not load Gmail") {
		t.Fatal("provider details exposed")
	}
}
