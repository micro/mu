package agent_test

import (
	"mu/agent"
	"mu/inbox"
	"mu/internal/auth"
	"mu/internal/thread"
	"mu/service/mail"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestCheckinContinuesOwnedHistoryOnce(t *testing.T) {
	owner := "checkin-flow-owner"
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true})
	defer auth.RemoveAccountForTest(owner)
	session, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	source := thread.Open(owner, "mail", "checkin-fixture")
	thread.Add(thread.Message{Account: owner, Thread: source.ID, Role: thread.RolePerson, Text: "How&rsquo;s your day?", From: "agent@" + mail.ConfiguredDomain(), To: owner + "+checkin@example.test", Ref: "initial"})
	request := func(id string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/checkin?id="+url.QueryEscape(id), nil)
		r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
		w := httptest.NewRecorder()
		agent.CheckinHandler(w, r)
		return w
	}
	w := request(source.ID)
	if w.Code != 303 {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	u, _ := url.Parse(w.Header().Get("Location"))
	id := u.Query().Get("session")
	messages := thread.Messages(owner, id, 100)
	if len(messages) != 1 || messages[0].Text != "How’s your day?" || messages[0].Role != thread.RoleAgent || messages[0].Ref != "initial" {
		t.Fatalf("bad import: %+v", messages)
	}
	if len(thread.List(owner, 0)) != 1 || thread.UnreadCount(owner) != 0 {
		t.Fatal("split or unread conversation")
	}
	thread.Add(thread.Message{Account: owner, Thread: source.ID, Text: "My mail reply", Ref: "<mail-reply@test>"})
	thread.Add(thread.Message{Account: owner, Thread: id, Role: thread.RoleAgent, Text: "Response from web", Ref: "answer"})
	if len(inbox.Bridge(owner)) != 3 {
		t.Fatal("checkin missing from IMAP")
	}
	request(source.ID)
	if len(thread.Messages(owner, id, 100)) != 3 {
		t.Fatal("duplicate history")
	}
	r := httptest.NewRequest("GET", w.Header().Get("Location"), nil)
	r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
	page := httptest.NewRecorder()
	agent.ConsoleHandler(page, r)
	if !strings.Contains(page.Body.String(), `aria-label="Send message"><span aria-hidden="true">↑</span></button>`) || !strings.Contains(page.Body.String(), `id="command-form"`) {
		t.Fatal("missing live check-in composer")
	}
	foreign := thread.Open("other-checkin-owner", "mail", "private")
	if request(foreign.ID).Code != 404 {
		t.Fatal("foreign history exposed")
	}
}

func TestImportedCheckinRemainsHistorical(t *testing.T) {
	owner := "imported-checkin-owner"
	t.Setenv("HOME", t.TempDir())
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true})
	defer auth.RemoveAccountForTest(owner)
	defer thread.Forget(owner)
	session, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	plan, err := thread.PreparePrivateRestore(owner, []thread.ExportThread{{
		Thread:   thread.Thread{ID: "archived-checkin", Account: "source", Client: "mail", Key: "archived-chain", Subject: "Old check-in", Started: now, Updated: now},
		Messages: []thread.Message{{ID: "archived-checkin-message", Thread: "archived-checkin", Account: "source", Role: thread.RoleAgent, Text: "How was your day?", From: "agent@" + mail.ConfiguredDomain(), To: "source+checkin@example.test", Ref: "<archived-checkin@example.test>", At: now}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if added, err := thread.RestorePrivate(plan); err != nil || added != 1 {
		t.Fatalf("restore = %d, %v", added, err)
	}

	r := httptest.NewRequest("GET", "/checkin?id=archived-checkin", nil)
	r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
	w := httptest.NewRecorder()
	agent.CheckinHandler(w, r)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/inbox?id=archived-checkin" {
		t.Fatalf("check-in redirect = %d %q", w.Code, w.Header().Get("Location"))
	}
	if got := thread.List(owner, 0); len(got) != 1 || !got[0].Imported {
		t.Fatalf("imported check-in was consolidated: %#v", got)
	}

	r = httptest.NewRequest("GET", w.Header().Get("Location"), nil)
	r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
	page := httptest.NewRecorder()
	inbox.Handler(page, r)
	_, main, _ := strings.Cut(page.Body.String(), "<main>")
	body := strings.SplitN(main, "</main>", 2)[0]
	if page.Code != http.StatusOK || !strings.Contains(body, "How was your day?") || strings.Contains(body, "Ask Micro") || strings.Contains(body, ">Reply<") {
		t.Fatalf("historical inbox page = %d: %s", page.Code, page.Body.String())
	}
}
