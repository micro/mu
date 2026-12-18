package events

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"mu/internal/auth"
)

func TestInboxDraftFormEscapesAndReturnsToSource(t *testing.T) {
	body := eventForm("token", &Draft{
		Title:     `<script>alert("title")</script>`,
		Note:      `<b>private</b>`,
		SourceID:  `thread"><script>`,
		SourceURL: `/inbox?id=thread%22%3E`,
	})
	for _, want := range []string{
		`value="&lt;script&gt;alert(&#34;title&#34;)&lt;/script&gt;"`,
		`&lt;b&gt;private&lt;/b&gt;`,
		`name="from" value="thread&#34;&gt;&lt;script&gt;"`,
		`href="/inbox?id=thread%22%3E"`,
		`aria-label="Back"><a href="/inbox?id=thread%22%3E">Conversation</a>`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("event draft missing %q: %s", want, body)
		}
	}
	if strings.Contains(body, `<script>`) || strings.Contains(body, `<b>private</b>`) {
		t.Fatal("draft rendered unescaped private content")
	}
}

func TestInboxEventHandoffRequiresCSRFAndPreservesSource(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "event-handoff-owner"
	auth.SetAccountForTest(&auth.Account{ID: owner})
	defer auth.RemoveAccountForTest(owner)
	session, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	defer auth.EndSession(session.Token)

	draft := &Draft{Title: "School trip", SourceID: "thread-1", SourceURL: "/inbox?id=thread-1"}
	values := url.Values{
		"action": {"create"}, "title": {"School trip"},
		"when": {"2030-07-22T10:00:00+01:00"}, "note": {"Bring lunch"}, "from": {"thread-1"},
	}
	post := func(withToken bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/events", strings.NewReader(values.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
		if withToken {
			r.Header.Set("X-CSRF-Token", auth.CSRFToken(r))
		}
		w := httptest.NewRecorder()
		HandlerWithDraft(w, r, draft)
		return w
	}
	if w := post(false); w.Code != http.StatusForbidden {
		t.Fatalf("missing CSRF = %d, want 403", w.Code)
	}
	w := post(true)
	if w.Code != http.StatusSeeOther || !strings.HasPrefix(w.Header().Get("Location"), "/events?id=") {
		t.Fatalf("create = %d location %q: %s", w.Code, w.Header().Get("Location"), w.Body.String())
	}
	items := List(owner)
	if len(items) != 1 || items[0].Source != draft.SourceURL || items[0].Title != "School trip" || items[0].Note != "Bring lunch" {
		t.Fatalf("created event lost handoff: %#v", items)
	}
	if err := Cancel(owner, items[0].ID); err != nil {
		t.Fatal(err)
	}
}

func TestInboxEventSourceIsNarrowlyValidated(t *testing.T) {
	for _, source := range []string{"", "https://example.com/inbox?id=x", "/events?id=x", "/inbox", "/inbox?id=x#fragment"} {
		if validInboxSource(source) {
			t.Fatalf("accepted source %q", source)
		}
	}
	if !validInboxSource("/inbox?id=owned-thread") {
		t.Fatal("valid Inbox source rejected")
	}
}
