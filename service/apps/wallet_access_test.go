package apps

import (
	"mu/internal/auth"
	"mu/x402/payment"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAppWalletPass(t *testing.T) {
	t.Setenv("MU_APP_PASS_KEY", strings.Repeat("k", 32))
	t.Setenv("MU_DOMAIN", "test.example")
	t.Setenv("X402_PAY_TO", "0x1111111111111111111111111111111111111111")
	t.Setenv("X402_VERSION", "2")
	a := deviceFixture(t)
	a.AuthorID = auth.OperatorID
	a.Price = 7
	target := "https://test.example/apps/" + a.Slug + "?access=x402"
	r := httptest.NewRequest("GET", target, nil)
	w := httptest.NewRecorder()
	Handler(w, r)
	if w.Code != 402 || w.Header().Get("Payment-Required") == "" || !strings.Contains(w.Body.String(), `"amount":"70000"`) {
		t.Fatal(w.Code, w.Body.String())
	}
	r.Header.Set("Payment-Signature", "simulated")
	calls := 0
	settle := func(_ *http.Request, op, url string) (*payment.SettleResponse, error) {
		calls++
		if op != passOperation || url != target {
			t.Fatal(op, url)
		}
		return &payment.SettleResponse{Success: calls > 1}, nil
	}
	w = httptest.NewRecorder()
	if ok, _ := walletAccess(w, r, a, settle); ok || len(w.Result().Cookies()) > 0 {
		t.Fatal("failed settlement issued a pass")
	}
	w = httptest.NewRecorder()
	if ok, _ := walletAccess(w, r, a, settle); !ok {
		t.Fatal("no pass")
	}
	c := w.Result().Cookies()[0]
	if !c.Secure || !c.HttpOnly || c.MaxAge != 3600 || w.Header().Get("Payment-Response") == "" {
		t.Fatal("invalid cookie or receipt")
	}
	for _, suffix := range []string{"", "?raw=1"} {
		r = httptest.NewRequest("GET", "https://test.example/apps/"+a.Slug+suffix, nil)
		r.AddCookie(c)
		w = httptest.NewRecorder()
		Handler(w, r)
		if w.Code != 200 || !strings.Contains(w.Body.String(), "html") && suffix == "" {
			t.Fatal(w.Code)
		}
	}
	a.ID = "replaced"
	if ok, _ := walletAccess(w, r, a, settle); ok {
		t.Fatal("pass survived replacement")
	}
	a.AuthorID = "creator"
	if ok, handled := walletAccess(w, httptest.NewRequest("GET", target, nil), a, settle); ok || handled || calls != 2 {
		t.Fatal("third-party app")
	}
}
