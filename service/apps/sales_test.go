package apps

import (
	"errors"
	"mu/internal/auth"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestPaidAccess(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const buyer = "paid-test-buyer"
	auth.SetAccountForTest(&auth.Account{ID: "seller", Approved: true})
	defer auth.RemoveAccountForTest("seller")
	auth.SetAccountForTest(&auth.Account{ID: buyer, Approved: true})
	defer auth.RemoveAccountForTest(buyer)
	session, e := auth.CreateSession(buyer)
	if e != nil {
		t.Fatal(e)
	}
	a, e := CreateApp("seller", "Sample", "paid-test-game", "", "", "<p>private-content</p>", "", 10, true)
	if e != nil {
		t.Fatal(e)
	}
	defer DeleteApp(a.Slug)
	old := ChargeUse
	defer func() { ChargeUse = old }()
	charges := 0
	ChargeUse = func(b, o, s, id string, p int, confirm bool) (bool, error) {
		if confirm {
			charges++
			return true, nil
		}
		if charges == 0 {
			return false, errors.New("unpaid")
		}
		return false, nil
	}
	call := func(method, path string, csrf bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/apps/"+a.Slug+path, strings.NewReader(url.Values{"id": {a.ID}, "price": {a.priceLabel()}}.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if path == "?json" {
			r.Header.Set("Accept", "application/json")
		}
		r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
		if csrf {
			r.Header.Set("X-CSRF-Token", auth.CSRFToken(r))
		}
		w := httptest.NewRecorder()
		Handler(w, r)
		return w
	}
	for _, path := range []string{"", "?raw=1", "?json", "?widget=1"} {
		if w := call("GET", path, false); strings.Contains(w.Body.String(), "private-content") {
			t.Fatal(path)
		}
	}
	if _, e := ForkApp(a.Slug, "other-copy", buyer, "buyer"); e == nil {
		t.Fatal("forked")
	}
	if call("POST", "/buy", false).Code != 403 || charges != 0 {
		t.Fatal("unconfirmed")
	}
	for range 2 {
		if w := call("POST", "/buy", true); w.Code != 303 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	if charges != 1 || !strings.Contains(call("GET", "?raw=1", false).Body.String(), "private-content") {
		t.Fatal("access after charge")
	}
}
func TestDollars(t *testing.T) {
	for _, s := range []string{"1e1", "-3", "0.99", "100", "1.999", "+2", "NaN"} {
		if _, ok := dollars(s); ok {
			t.Fatal(s)
		}
	}
	if n, ok := dollars("4.99"); !ok || n != 499 {
		t.Fatal(n)
	}
}
