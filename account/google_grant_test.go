package account

import (
	"mu/internal/auth"
	"mu/internal/google"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestGoogleServiceDisconnectFromAccountOrContacts(t *testing.T) {
	t.Setenv("GOOGLE_CLIENT_ID", "test")
	t.Setenv("GOOGLE_CLIENT_SECRET", "test")
	const owner = "google_service_test"
	if err := auth.Create(&auth.Account{ID: owner, Email: "service@example.test", Secret: "chosen-password", SecretSet: true}); err != nil {
		t.Fatal(err)
	}
	session, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	scopes := []string{google.ContactsScope, google.GmailScope}
	google.Store(owner, "service@example.test", "fixture", scopes)
	request := func(service, ret string, csrf bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/oauth2/google/disconnect", nil)
		r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
		values := url.Values{"service": {service}, "return": {ret}}
		if csrf {
			values.Set("_csrf", auth.CSRFToken(r))
		}
		r = httptest.NewRequest("POST", "/oauth2/google/disconnect", strings.NewReader(values.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
		w := httptest.NewRecorder()
		GoogleGrantDisconnect(w, r)
		return w
	}
	if w := request("contacts", "/contacts", false); w.Code != 403 || !google.HasScope(owner, google.ContactsScope) {
		t.Fatal("missing CSRF accepted")
	}
	if w := request("invalid", "/account", true); w.Code != 400 {
		t.Fatalf("invalid service accepted: %d", w.Code)
	}
	if w := request("contacts", "/contacts", true); w.Code != 303 || w.Header().Get("Location") != "/contacts?connection=service-disconnected" {
		t.Fatalf("contacts disconnect: %d %s", w.Code, w.Header().Get("Location"))
	}
	if google.HasScope(owner, google.ContactsScope) || !google.HasScope(owner, google.GmailScope) {
		t.Fatal("wrong scope changed")
	}
	acc, _ := auth.GetAccount(owner)
	r := httptest.NewRequest("GET", "/account", nil)
	r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
	body := renderGoogleCard(r, acc, "service-disconnected")
	for _, text := range []string{`aria-label="Disconnect Gmail in Micro"`, `aria-label="Connect Contacts"`, "Disconnected in Micro", "Disconnect all services"} {
		if !strings.Contains(body, text) {
			t.Fatalf("missing connection control: %s", text)
		}
	}
	if w := request("gmail", "/account", true); w.Code != 303 || google.HasScope(owner, google.GmailScope) {
		t.Fatal("account service disconnect failed")
	}
	if !strings.Contains(renderGoogleCard(r, acc, ""), "Disconnect all services") {
		t.Fatal("cannot revoke shared grant after disconnecting individual services")
	}
}
