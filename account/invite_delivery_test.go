package account

import (
	"errors"
	"mu/internal/app"
	"mu/internal/auth"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestInviteDeliveryAndManualLink(t *testing.T) {
	const owner = "invite_delivery_owner"
	if err := auth.Create(&auth.Account{ID: owner, Name: "Owner"}); err != nil {
		t.Fatal(err)
	}
	session, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	original := app.EmailSender
	t.Cleanup(func() { app.EmailSender = original })
	for _, tc := range []struct {
		name, status string
		sender       func(string, string, string, string, string) error
	}{
		{"unconfigured", "Email is not configured", nil},
		{"failed", "Email could not be sent", func(string, string, string, string, string) error { return errors.New("provider unavailable") }},
		{"delivered", "The invitation email was sent", func(string, string, string, string, string) error { return nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app.EmailSender = tc.sender
			r := httptest.NewRequest("POST", "http://family.example/invite", strings.NewReader(url.Values{"email": {"partner@example.org"}}.Encode()))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
			r.Header.Set("X-CSRF-Token", auth.CSRFToken(r))
			w := httptest.NewRecorder()
			InviteHandler(w, r)
			if w.Code != 200 {
				t.Fatalf("status %d: %s", w.Code, w.Body.String())
			}
			for _, want := range []string{tc.status, "Single-use invitation link", "http://family.example/signup?invite="} {
				if !strings.Contains(w.Body.String(), want) {
					t.Fatalf("missing %q", want)
				}
			}
			if w.Header().Get("Cache-Control") != "private, no-store" {
				t.Fatal("invitation can be cached")
			}
		})
	}
	// Missing CSRF must not mint a link, even with a valid session.
	r := httptest.NewRequest("POST", "/invite", strings.NewReader("email=partner@example.org"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
	w := httptest.NewRecorder()
	InviteHandler(w, r)
	if w.Code != 403 {
		t.Fatalf("missing CSRF returned %d", w.Code)
	}
}
