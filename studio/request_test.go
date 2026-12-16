package studio

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"mu/internal/market"
)

func TestGuestCommission(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("MU_DOMAIN", "micro.mu")
	t.Setenv("STRIPE_SECRET_KEY", "test")
	t.Setenv("STRIPE_WEBHOOK_SECRET", "test")
	old := market.Stripe
	defer func() { market.Stripe = old }()
	var submitted string
	market.Stripe = func(ctx context.Context, m, path string, f url.Values, key, account string, out any) error {
		if m != "POST" || f.Get("line_items[0][price_data][unit_amount]") != "9900" || strings.Contains(f.Encode(), "confidential") {
			t.Fatal("incorrect price or brief leak")
		}
		submitted = f.Get("client_reference_id")
		return json.Unmarshal([]byte(`{"url":"https://checkout.stripe.test/guest","id":"cs_guest"}`), out)
	}
	run := func(path, method, origin string, form url.Values, cookie *http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "https://micro.mu"+path, strings.NewReader(form.Encode()))
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		Handler(w, r)
		return w
	}
	w := run(requestPath, "GET", "", nil, nil)
	m := regexp.MustCompile(`name="id" value="([^"]+)"`).FindStringSubmatch(w.Body.String())
	if len(m) != 2 || !strings.Contains(w.Body.String(), "Pay $99") || strings.Contains(w.Body.String(), "checked") {
		t.Fatal(w.Code, "missing form or catalogue preselected")
	}
	var cookie *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == "__Host-studio-guest" {
			cookie = c
		}
	}
	if cookie == nil || !cookie.Secure || !cookie.HttpOnly {
		t.Fatal("guest access")
	}
	f := url.Values{"id": {m[1]}, "email": {"buyer@example.com"}, "brief": {"confidential calculator"}, "amount": {"1"}}
	if run(requestPath, "POST", "https://example.org", f, cookie).Code != 403 || submitted != "" {
		t.Fatal("cross-origin post")
	}
	if got := run(requestPath, "POST", "https://micro.mu", f, cookie); got.Code != 303 || submitted != m[1] {
		t.Fatal("checkout", got.Code, got.Body.String())
	}
	path := requestPath + "&order=" + submitted
	if run(path, "GET", "", nil, nil).Code != 404 {
		t.Fatal("guest access leaked")
	}
	if !strings.Contains(run(path, "GET", "", nil, cookie).Body.String(), "Waiting for confirmation") {
		t.Fatal("redirect implied payment")
	}
	if run(queuePath, "GET", "", nil, cookie).Code != 403 {
		t.Fatal("guest reached queue")
	}
}
