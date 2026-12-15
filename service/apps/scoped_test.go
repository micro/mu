package apps

import (
	"mu/internal/auth"
	"mu/internal/service"
	"mu/service/mail"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestScopedSDK(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := service.Register(mail.Spec); err != nil {
		t.Fatal(err)
	}
	if publicServiceRead("mail", "Unread") || appMethodAllowed("mail", "Send") || appMethodAllowed("mail", "Server.Unread") {
		t.Fatal("unexpected mail permission")
	}
	auth.SetAccountForTest(&auth.Account{ID: "sdk-owner", Approved: true})
	defer auth.RemoveAccountForTest("sdk-owner")
	s, err := auth.CreateSession("sdk-owner")
	if err != nil {
		t.Fatal(err)
	}
	defer auth.EndSession(s.Token)
	check := func(method, args string, login, csrf bool, want int) {
		t.Helper()
		r := httptest.NewRequest("POST", "/apps/example/sdk/service", strings.NewReader(`{"service":"mail","method":"`+method+`","args":`+args+`}`))
		r.Header.Set("Content-Type", "application/json")
		if login {
			r.AddCookie(&http.Cookie{Name: "session", Value: s.Token})
		}
		if csrf {
			r.Header.Set("X-CSRF-Token", auth.CSRFToken(r))
		}
		w := httptest.NewRecorder()
		handleSDKService(w, r, "example")
		if w.Code != want {
			t.Fatalf("%s got %d want %d: %s", method, w.Code, want, w.Body.String())
		}
		if want == 200 && !strings.Contains(w.Body.String(), `"count":0`) {
			t.Fatal(w.Body.String())
		}
	}
	check("Unread", "{}", false, false, 401)
	check("Unread", "{}", true, false, 403)
	check("Unread", `{"account_id":"other"}`, true, true, 200)
	check("Read", "{}", true, true, 404)
	check("Send", "{}", true, true, 404)
	check("MarkRead", `{"all":true}`, true, true, 403)
	check("MarkRead", `{"ids":["1","2"]}`, true, true, 403)
	check("MarkRead", `{"ids":["1"],"ALL":true}`, true, true, 403)
	check("MarkRead", `{"ids":["missing"]}`, true, true, 400)
}
