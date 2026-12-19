package inbox

import (
	"mu/internal/auth"
	"mu/internal/thread"
	"mu/service/contacts"
	"mu/service/mail"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestComposeChoiceAndReply(t *testing.T) {
	for _, tc := range []struct {
		mode, to string
		want     string
	}{
		{"assistant", "", `value="assistant" checked`},
		{"email", "friend@example.com", `value="email" checked`},
	} {
		r := httptest.NewRequest("GET", "/inbox/new", nil)
		w := httptest.NewRecorder()
		writeOne(w, r, "compose_test", form{Mode: tc.mode, To: tc.to, Kind: kindMessage})
		body := w.Body.String()
		if !strings.Contains(body, tc.want) {
			t.Fatalf("choice missing: %s", tc.mode)
		}
		if tc.mode == "assistant" && !strings.Contains(body, `required hidden disabled`) {
			t.Fatal("assistant asks for a recipient")
		}
		if !strings.Contains(body, `name="body"`) || !strings.Contains(body, `name="subject"`) {
			t.Fatal("composer fields missing")
		}
	}
	for _, tc := range []struct {
		to  string
		ask bool
	}{
		{mail.AgentMailbox, false},
		{mail.AgentMailbox + "@" + mail.ConfiguredDomain(), false},
		{"agent@unrelated.example", true},
		{"friend@example.com", true},
	} {
		bar := actionBar(&thread.Thread{ID: "thread-1", Client: "mail"}, tc.to, true)
		if strings.Contains(bar, "Ask Micro") != tc.ask {
			t.Errorf("wrong action for %s", tc.to)
		}
		if !strings.Contains(bar, ">Reply</a>") {
			t.Errorf("reply missing for %s", tc.to)
		}
		if !strings.Contains(bar, `href="/events?new=1&amp;source=thread-1"`) || !strings.Contains(bar, ">Add event</a>") {
			t.Errorf("event handoff missing for %s", tc.to)
		}
	}
}

func TestAssistantReplyIgnoresOwnersMailAddress(t *testing.T) {
	owner := "compose_owner"
	address := mail.EmailForUser(owner, mail.ConfiguredDomain())
	th := &thread.Thread{Client: mailClient, Parties: []thread.Party{{Kind: thread.RolePerson, Key: address}, {Kind: thread.RolePerson, Key: mail.AgentMailbox}}}
	msgs := []thread.Message{{Role: thread.RolePerson, From: address, To: mail.AgentMailbox}}
	if got := replyTo(owner, th, msgs); got != mail.AgentMailbox {
		t.Fatalf("reply addressed to %q", got)
	}
}

func TestContactOpensComposeWithoutSending(t *testing.T) {
	const owner = "contact_compose_test"
	if err := auth.Create(&auth.Account{ID: owner, Secret: "test-password"}); err != nil {
		t.Fatal(err)
	}
	session, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := contacts.Add(owner, "Friend", "friend@example.test", "", ""); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(whoIsHere(owner), `value="friend@example.test" label="Friend"`) {
		t.Fatal("saved contact missing from recipient picker")
	}
	r := httptest.NewRequest("POST", "/inbox/new", nil)
	r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
	values := url.Values{"action": {"compose"}, "mode": {"email"}, "to": {"friend@example.test"}, "body": {"Must not be sent"}, "_csrf": {auth.CSRFToken(r)}}
	r = httptest.NewRequest("POST", "/inbox/new", strings.NewReader(values.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
	w := httptest.NewRecorder()
	NewHandler(w, r)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `value="friend@example.test"`) || !strings.Contains(w.Body.String(), `value="email" checked`) || strings.Contains(w.Body.String(), "Must not be sent") {
		t.Fatalf("contact action did not open a blank composer: %d", w.Code)
	}
}
