package mail

import (
	"mu/internal/auth"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestInboxZero(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "zero-owner"
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true})
	defer auth.RemoveAccountForTest(owner)
	s, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	defer auth.EndSession(s.Token)
	old := messages
	defer func() { messages = old }()
	messages = []*Message{{ID: "a", ToID: owner, Body: "<script>attack()</script>"}, {ID: "b", ToID: owner, Body: "second message"}, {ID: "c", ToID: "other", Body: "private content"}, {ID: "d", ToID: owner, Spam: true}}
	request := func(method, path, form string, signed, token bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/mail/zero"+path, strings.NewReader(form))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if signed {
			r.AddCookie(&http.Cookie{Name: "session", Value: s.Token})
		}
		if token {
			r.Header.Set("X-CSRF-Token", auth.CSRFToken(r))
		}
		w := httptest.NewRecorder()
		ZeroHandler(w, r)
		return w
	}
	if request("GET", "", "", false, false).Code == 200 {
		t.Fatal("guest allowed")
	}
	w := request("GET", "?id=c", "", true, false)
	body := w.Body.String()
	if w.Code != 200 || !strings.Contains(body, "2 unread") || !strings.Contains(body, "&lt;script&gt;attack") || strings.Contains(body, "private content") || strings.Contains(body, "<script>attack") {
		t.Fatal("unsafe or missing preview", w.Code)
	}
	if !strings.Contains(request("GET", "?id=b", "", true, false).Body.String(), "second message") || messages[0].Read || messages[1].Read {
		t.Fatal("skip")
	}
	if request("POST", "", "id=a", true, false).Code != 403 || request("POST", "", "id=c", true, true).Code != 400 {
		t.Fatal("invalid request allowed")
	}
	if request("POST", "", "id=a", true, true).Code != 303 || !messages[0].Read || messages[1].Read || messages[2].Read {
		t.Fatal("mark read")
	}
}
