package billing

import (
	"mu/internal/auth"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTopupApp(t *testing.T) {
	for _, s := range []string{"//evil.example", "../account", "x%22", "foo%26bar", "foo%2Fbuy", ""} {
		if got := topupApp(httptest.NewRequest("GET", "/account/topup?app="+s, nil)); got != "" {
			t.Fatal(got)
		}
	}
	slug := topupApp(httptest.NewRequest("GET", "/account/topup?app=weekly-list", nil))
	for _, path := range []string{"/stripe/checkout", "/stripe/success?session_id={CHECKOUT_SESSION_ID}", "/account/topup?error=retry"} {
		next := httptest.NewRequest("GET", withTopupApp(path, slug), nil)
		if topupApp(next) != "weekly-list" || next.URL.Query().Get("session_id") != httptest.NewRequest("GET", path, nil).URL.Query().Get("session_id") {
			t.Fatal(next.URL)
		}
	}
}

func TestAppTopupReturn(t *testing.T) {
	acc := subscriptionFixture(t)
	session, err := auth.CreateSession(acc.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer auth.EndSession(session.Token)
	old := http.DefaultClient
	defer func() { http.DefaultClient = old }()
	status := "unpaid"
	http.DefaultClient = &http.Client{Transport: stripeTransport(func(r *http.Request) (*http.Response, error) {
		return stripeResponse(map[string]any{"id": "cs_app_topup", "payment_status": status, "metadata": map[string]string{"user_id": acc.ID, "credits": "100"}}), nil
	})}
	before := Balance(acc.ID)
	for _, paid := range []bool{false, true, true} {
		if paid {
			status = "paid"
		}
		r := httptest.NewRequest("GET", "/stripe/success?session_id=cs_app_topup&app=weekly-list", nil)
		r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
		w := httptest.NewRecorder()
		handleStripeSuccess(w, r)
		if paid {
			if w.Code != 303 || w.Header().Get("Location") != "/apps/weekly-list" || Balance(acc.ID) != before+100 {
				t.Fatalf("return %d %s balance %d", w.Code, w.Header().Get("Location"), Balance(acc.ID))
			}
		} else if w.Code != 200 || Balance(acc.ID) != before {
			t.Fatal("unconfirmed checkout treated as paid")
		}
	}
}
