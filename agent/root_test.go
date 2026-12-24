package agent

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/thread"
)

func TestRootPanelAndQueuedSubmission(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "root_panel_owner"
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
	thread.Visit(owner, old.ID)
	thread.Add(thread.Message{Account: owner, Thread: old.ID, Role: thread.RolePerson, Text: "old private chat"})
	panel := func() *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/agent?view=root", nil)
		r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
		w := httptest.NewRecorder()
		ConsoleHandler(w, r)
		return w
	}
	w := panel()
	root := thread.Root(owner)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `data-root="true"`) ||
		!strings.Contains(w.Body.String(), `data-thread="`+root.ID+`"`) ||
		strings.Contains(w.Body.String(), "old private chat") || root.ID == old.ID {
		t.Fatal("opening the panel did not resolve an independent root conversation")
	}
	if recent := RecentConversation(owner, ""); recent == nil || recent.ID != old.ID {
		t.Fatal("root conversation displaced the latest ordinary chat")
	}
	for _, chat := range chatThreads(owner, "", false) {
		if chat.ID == root.ID {
			t.Fatal("root conversation appeared in ordinary chat selection")
		}
	}
	id, err := queuePrompt(owner, root.ID, "first message", "root-message-0001", "", "", ClientContext{})
	if err != nil {
		t.Fatal(err)
	}
	retry, err := queuePrompt(owner, root.ID, "first message", "root-message-0001", "", "", ClientContext{})
	if err != nil || retry != id || len(thread.Messages(owner, id, 0)) != 1 {
		t.Fatalf("retry was not deduplicated: %q, %v", retry, err)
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
	payload := `{"context_id":"` + root.ID + `","prompt":"first message","message_id":"root-message-0001"}`
	if got := post(payload, "application/vnd.micro.queued+json", true); got.Code != http.StatusAccepted || !strings.Contains(got.Body.String(), id) {
		t.Fatalf("queued root conversation returned %d: %s", got.Code, got.Body.String())
	}
	if got := post(payload, "application/vnd.micro.queued+json", false); got.Code != http.StatusForbidden {
		t.Fatalf("root conversation accepted without CSRF: %d", got.Code)
	}
	w = panel()
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `data-thread="`+id+`"`) || !strings.Contains(w.Body.String(), "first message") || strings.Contains(w.Body.String(), "old private chat") {
		t.Fatal("panel failed to resume its root conversation")
	}
	thread.Add(thread.Message{Account: owner, Thread: id, Role: thread.RolePerson, Text: `<img src=x onerror=alert(1)>`})
	thread.Add(thread.Message{Account: owner, Thread: id, Role: thread.RoleAgent, Text: `<script>alert(2)</script>`})
	w = panel()
	if strings.Contains(w.Body.String(), `<img src=x onerror=alert(1)>`) || strings.Contains(w.Body.String(), `<script>alert(2)</script>`) || !strings.Contains(w.Body.String(), `&lt;img`) {
		t.Fatal("root transcript rendered untrusted text as HTML")
	}
	if w.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatal("root panel is cacheable")
	}
	unauth := httptest.NewRecorder()
	ConsoleHandler(unauth, httptest.NewRequest(http.MethodGet, "/agent?view=root", nil))
	if unauth.Code != http.StatusUnauthorized {
		t.Fatal("root panel accessible without authentication")
	}
}
