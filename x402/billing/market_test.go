package billing

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	"mu/internal/market"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestPlatformAppWebhook(t *testing.T) {
	acc := subscriptionFixture(t)
	acc.Admin = true
	old := market.Stripe
	RegisterMarket()
	defer func() { market.Stripe = old }()
	t.Setenv("STRIPE_CONNECT_WEBHOOK_SECRET", "")
	var ref string
	calls := 0
	billingHTTP = &http.Client{Transport: stripeTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Path != "/v1/checkout/sessions" || r.Header.Get("Stripe-Account") != "" {
			t.Fatal(r.URL)
		}
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		ref = r.Form.Get("client_reference_id")
		if ref == "" || ref != r.Form.Get("metadata[mu_app]") || r.Form.Has("payment_intent_data[application_fee_amount]") {
			t.Fatal(r.Form)
		}
		return stripeResponse(map[string]any{"id": "cs_platform_" + ref, "url": "https://checkout.stripe.com/test"}), nil
	})}
	item := market.Item{ID: "original", Owner: "third-party", Title: "Original", Cents: 499, HTML: "demo", URL: "https://example.org/apps/demo"}
	if _, err := market.Checkout(context.Background(), item, "buyer"); err == nil || calls != 0 {
		t.Fatal("third party reached platform checkout")
	}
	item.Owner = acc.ID
	if _, err := market.Checkout(context.Background(), item, "buyer"); err != nil || calls != 1 {
		t.Fatal(err, calls)
	}
	send := func(kind string, obj map[string]any, valid bool) int {
		body, _ := json.Marshal(map[string]any{"type": kind, "data": map[string]any{"object": obj}})
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		r := httptest.NewRequest("POST", "/stripe/webhook", strings.NewReader(string(body)))
		if valid {
			r.Header.Set("Stripe-Signature", "t="+ts+",v1="+computeHMAC(ts+"."+string(body), "whsec_fixture"))
		}
		w := httptest.NewRecorder()
		HandleStripeWebhook(w, r)
		return w.Code
	}
	s := map[string]any{"id": "cs_platform_" + ref, "client_reference_id": ref, "metadata": map[string]string{"mu_app": ref}, "payment_intent": "pi_" + ref, "currency": "usd", "amount_total": 499, "status": "complete", "payment_status": "paid", "mode": "payment"}
	if send("checkout.session.completed", s, false) == 200 || market.Owns(item.ID, acc.ID, "buyer") {
		t.Fatal("unsigned settlement")
	}
	for range 2 {
		if code := send("checkout.session.completed", s, true); code != 200 {
			t.Fatal(code)
		}
	}
	report, err := market.Sales(acc.ID)
	if err != nil || report.Count != 1 || report.Gross != 499 || report.Fees != 0 || !market.Owns(item.ID, acc.ID, "buyer") {
		t.Fatal(report, err)
	}
	if send("charge.refunded", map[string]any{"refunded": true, "payment_intent": "pi_" + ref}, true) != 200 || market.Owns(item.ID, acc.ID, "buyer") {
		t.Fatal("refund failed")
	}
}

func TestStudioPaymentWebhook(t *testing.T) {
	subscriptionFixture(t)
	old := market.Stripe
	RegisterMarket()
	defer func() { market.Stripe = old }()
	ref := uuid.NewString()
	billingHTTP = &http.Client{Transport: stripeTransport(func(r *http.Request) (*http.Response, error) {
		if err := r.ParseForm(); err != nil || r.Form.Get("metadata[mu_studio]") != ref || r.Form.Has("metadata[mu_app]") || r.Header.Get("Stripe-Account") != "" {
			t.Fatal("wrong checkout", err)
		}
		return stripeResponse(map[string]any{"id": "cs_platform_" + ref, "url": "https://checkout.stripe.com/test"}), nil
	})}
	c := market.Commission{ID: ref, Buyer: "buyer", Brief: "Build a quiz", Email: "user@example.org", Cents: 9900}
	if _, err := market.CommissionCheckout(t.Context(), c, "https://micro.mu"); err != nil {
		t.Fatal(err)
	}
	send := func(kind string, obj map[string]any, valid bool) int {
		body, _ := json.Marshal(map[string]any{"type": kind, "data": map[string]any{"object": obj}})
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		r := httptest.NewRequest("POST", "/stripe/webhook", strings.NewReader(string(body)))
		if valid {
			r.Header.Set("Stripe-Signature", "t="+ts+",v1="+computeHMAC(ts+"."+string(body), "whsec_fixture"))
		}
		w := httptest.NewRecorder()
		HandleStripeWebhook(w, r)
		return w.Code
	}
	s := map[string]any{"id": "cs_platform_" + ref, "client_reference_id": ref, "metadata": map[string]string{"mu_studio": ref}, "payment_intent": "pi_" + ref, "currency": "usd", "amount_total": 9900, "status": "complete", "payment_status": "paid", "mode": "payment"}

	check := func(stage string) {
		got, err := market.CommissionFor(ref, c.Buyer)
		if err != nil || got.Stage != stage {
			t.Fatal(got.Stage, err)
		}
	}
	if send("checkout.session.completed", s, false) == 200 {
		t.Fatal("unsigned request")
	}
	check("pending")
	for range 2 {
		if send("checkout.session.completed", s, true) != 200 {
			t.Fatal("payment failed")
		}
		check("queued")
	}
	if send("charge.refunded", map[string]any{"refunded": true, "payment_intent": "pi_" + ref}, true) != 200 {
		t.Fatal("refund failed")
	}
	check("revoked")
}
