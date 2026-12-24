package agent

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/thread"
)

func TestPrimaryConversationIdentity(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	owner := "primary-owner"
	thread.Open(owner, thread.WebClient, "existing-chat")
	if primaryConversation(owner) != nil {
		t.Fatal("an existing chat became primary")
	}

}

func TestPrimaryPanelAndQueuedSubmission(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "primary_panel_owner"
	if err := auth.Create(&auth.Account{ID: owner, Admin: true, Created: time.Now()}); err != nil {
		t.Fatal(err)
	}
	session, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	defer auth.EndSession(session.Token)
	oldReady := app.AgentReady
	app.AgentReady = func() bool { return true }
	defer func() { app.AgentReady = oldReady }()
	replies.once.Do(func() {})
	replies.jobs = map[string]pendingReply{}
	replies.active = map[string]string{}
	old := thread.Open(owner, thread.WebClient, "older")
	thread.Add(thread.Message{Account: owner, Thread: old.ID, Role: thread.RolePerson, Text: "old private chat"})
	panel := func() *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/agent?view=primary", nil)
		r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
		w := httptest.NewRecorder()
		ConsoleHandler(w, r)
		return w
	}
	w := panel()
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `data-primary="true"`) || strings.Contains(w.Body.String(), "old private chat") || primaryConversation(owner) != nil {
		t.Fatal("opening the panel exposed an old chat or created a primary thread")
	}
	id, err := queuePrompt(owner, "", "first message", "primary-message-0001", "", "", ClientContext{}, true)
	if err != nil {
		t.Fatal(err)
	}
	retry, err := queuePrompt(owner, "", "first message", "primary-message-0001", "", "", ClientContext{}, true)
	if err != nil || retry != id || len(thread.Messages(owner, id, 0)) != 1 {
		t.Fatalf("retry was not deduplicated: %q, %v", retry, err)
	}
	if _, err := queuePrompt(owner, old.ID, "wrong thread", "primary-message-0002", "", "", ClientContext{}, true); err == nil {
		t.Fatal("an existing chat was accepted as the primary")
	}
	post := func(body, accept string, csrf bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/agent", strings.NewReader(body))
		r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", accept)
		if csrf {
			r.Header.Set("X-CSRF-Token", auth.CSRFToken(r))
		}
		w := httptest.NewRecorder()
		Handler(w, r)
		return w
	}
	payload := `{"primary":true,"prompt":"first message","message_id":"primary-message-0001"}`
	if got := post(payload, "application/vnd.micro.queued+json", true); got.Code != http.StatusAccepted || !strings.Contains(got.Body.String(), id) {
		t.Fatalf("queued primary returned %d: %s", got.Code, got.Body.String())
	}
	if got := post(payload, "application/vnd.micro.queued+json", false); got.Code != http.StatusForbidden {
		t.Fatalf("primary accepted without CSRF: %d", got.Code)
	}
	if got := post(payload, "text/event-stream", true); got.Code != http.StatusBadRequest {
		t.Fatalf("non-queued primary returned %d", got.Code)
	}
	w = panel()
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `data-thread="`+id+`"`) || !strings.Contains(w.Body.String(), "first message") || strings.Contains(w.Body.String(), "old private chat") {
		t.Fatal("panel failed to resume its dedicated primary conversation")
	}
	thread.Add(thread.Message{Account: owner, Thread: id, Role: thread.RolePerson, Text: `<img src=x onerror=alert(1)>`})
	thread.Add(thread.Message{Account: owner, Thread: id, Role: thread.RoleAgent, Text: `<script>alert(2)</script>`})
	w = panel()
	if strings.Contains(w.Body.String(), `<img src=x onerror=alert(1)>`) || strings.Contains(w.Body.String(), `<script>alert(2)</script>`) || !strings.Contains(w.Body.String(), `&lt;img`) {
		t.Fatal("primary transcript rendered untrusted text as HTML")
	}
	if w.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatal("primary panel is cacheable")
	}
	unauth := httptest.NewRecorder()
	ConsoleHandler(unauth, httptest.NewRequest(http.MethodGet, "/agent?view=primary", nil))
	if unauth.Code != http.StatusUnauthorized {
		t.Fatal("primary panel accessible without authentication")
	}
}

func TestPrimaryConcurrentAndReload(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	owner := "primary-owner"
	existing := thread.Open(owner, thread.WebClient, "existing-chat")
	const count = 32
	ids := make(chan string, count)
	var wg sync.WaitGroup
	for i := 0; i < count; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ids <- openPrimaryConversation(owner).ID
		}()
	}
	wg.Wait()
	close(ids)
	id := ""
	for got := range ids {
		if id == "" {
			id = got
		}
		if got != id || got == existing.ID {
			t.Fatalf("primary identity = %q, want %q distinct from existing", got, id)
		}
	}
	if other := openPrimaryConversation("another-owner"); other.ID == id {
		t.Fatal("different accounts share a primary")
	}
	if thread.Get("another-owner", id) != nil {
		t.Fatal("primary visible to another account")
	}
	if err := thread.Flush(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", t.TempDir())
	thread.Load()
	t.Setenv("HOME", home)
	thread.Load()
	if got := primaryConversation(owner); got == nil || got.ID != id {
		t.Fatal("primary identity did not survive reload")
	}
	thread.Delete(owner, id)
	if primaryConversation(owner) != nil || openPrimaryConversation(owner).ID == id {
		t.Fatal("deleting primary did not allow a fresh conversation")
	}
}
