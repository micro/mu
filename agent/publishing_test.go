package agent

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"mu/internal/auth"
	"mu/internal/pay"
)

func TestAgentPublishingIsSeparate(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "agent-publishing-owner"
	auth.SetAccountForTest(&auth.Account{ID: owner, Admin: true, Approved: true})
	defer auth.RemoveAccountForTest(owner)
	sess, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	a, _, err := CreateAgent(owner, "Publishing fixture", Hosted, "Help me plan.", "", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := SetPay(owner, a.ID, &pay.Policy{Enabled: true, Price: 300, Currency: "gbp", Minutes: 60, ReturnUrl: "https://example.org/session"}); err != nil {
		t.Fatal(err)
	}
	secret := For(owner, a.ID).PaySecret
	request := func(path string, form url.Values, csrf bool) *httptest.ResponseRecorder {
		t.Helper()
		method := "GET"
		if form != nil {
			method = "POST"
		}
		r := httptest.NewRequest(method, path, strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.AddCookie(&http.Cookie{Name: "session", Value: sess.Token})
		if csrf {
			r.Header.Set("X-CSRF-Token", auth.CSRFToken(r))
		}
		w := httptest.NewRecorder()
		if path == "/agents/data" {
			AgentsHandler(w, r)
		} else {
			NewAgentHandler(w, r)
		}
		return w
	}
	for _, path := range []string{"/agent/new", "/agent/new?fork=" + a.ID, "/agent/new?id=" + a.ID} {
		body := request(path, nil, false).Body.String()
		if !strings.Contains(body, "b-prompt") || strings.Contains(body, "view=publishing") != strings.Contains(path, "?id=") {
			t.Fatalf("wrong editor at %s", path)
		}
		for _, field := range []string{"b-pay", "b-booking", "pay_present", "profile_public", "Configure app", secret} {
			if strings.Contains(body, field) {
				t.Fatal("publishing settings in editor")
			}
		}
	}
	path := publishingURL(a.ID)
	body := request(path, nil, false).Body.String()
	for _, want := range []string{"b-pay-price", "b-booking", "Configure app", secret} {
		if !strings.Contains(body, want) {
			t.Fatal("missing publishing setting")
		}
	}
	profile := url.Values{"section": {"profile"}, "profile_public": {"true"}, "website": {"https://example.org"}}
	if w := request(path, profile, false); w.Code != 403 {
		t.Fatal("publishing requires CSRF")
	}
	if w := request(path, profile, true); w.Code != 303 {
		t.Fatalf("save profile: %d", w.Code)
	}
	if w := request("/agents/data", url.Values{"action": {"save"}, "id": {a.ID}, "name": {a.Name}, "prompt": {"Updated prompt"}}, true); w.Code != 200 {
		t.Fatalf("edit agent: %d", w.Code)
	}
	got := For(owner, a.ID)
	if got.Prompt != "Updated prompt" || !got.ProfilePublic || got.Website != "https://example.org" || got.Pay == nil || got.Pay.Price != 300 || got.PaySecret != secret {
		t.Fatal("agent and profile edits must preserve publishing settings")
	}
	sessions := url.Values{"section": {"sessions"}, "pay_enabled": {"true"}, "pay_currency": {"gbp"}, "pay_price": {"500"}, "pay_minutes": {"60"}, "pay_return": {"https://example.org/session"}}
	if w := request(path, sessions, true); w.Code != 303 {
		t.Fatalf("save sessions: %d", w.Code)
	}
	if got := For(owner, a.ID); got.Pay.Price != 500 || !got.ProfilePublic || got.Website != "https://example.org" || got.Prompt != "Updated prompt" {
		t.Fatal("billing edits must preserve the public profile and prompt")
	}
}
