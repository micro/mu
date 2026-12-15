package market

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/url"
	"path/filepath"
	"testing"
)

func TestPurchase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	db, e := database(path)
	if e != nil {
		t.Fatal(e)
	}
	old, request := open, Stripe
	defer func() { open, Stripe = old, request; db.Close() }()
	open = func() (*sql.DB, error) { return db, nil }
	t.Setenv("STRIPE_SECRET_KEY", "sk_test")
	t.Setenv("STRIPE_CONNECT_WEBHOOK_SECRET", "whsec_test")
	var ref string
	Stripe = func(ctx context.Context, m, path string, f url.Values, key, account string, out any) error {
		var body string
		switch path {
		case "accounts":
			body = `{"id":"acct_one"}`
		case "account_links":
			body = `{"url":"https://connect.stripe.test"}`
		case "accounts/acct_one":
			body = `{"charges_enabled":true,"payouts_enabled":true}`
		case "checkout/sessions":
			if account != "acct_one" || f.Get("payment_intent_data[application_fee_amount]") != "50" || f.Get("line_items[0][price_data][unit_amount]") != "499" {
				t.Fatal(f)
			}
			ref = f.Get("client_reference_id")
			if ref == "" || key != "app-"+ref {
				t.Fatal("missing checkout identity")
			}
			body = `{"url":"https://checkout.stripe.test","id":"cs_one"}`
		case "checkout/sessions/cs_one":
			body = `{"status":"open","url":"https://checkout.stripe.test","id":"cs_one"}`
		default:
			t.Fatal(path)
		}
		return json.Unmarshal([]byte(body), out)
	}
	ctx := context.Background()
	if _, e := Connect(ctx, "creator", "https://micro.test"); e != nil {
		t.Fatal(e)
	}
	item := Item{ID: "game", Title: "Game", HTML: "version one", Owner: "creator", Cents: 499, URL: "https://micro.test/apps/game"}
	for range 2 {
		if link, e := Checkout(ctx, item, "buyer"); e != nil || link != "https://checkout.stripe.test" {
			t.Fatal(link, e)
		}
	}
	if Owns("game", "creator", "buyer") {
		t.Fatal("unpaid")
	}
	s := session{ID: "cs_one", Mode: "payment", Currency: "usd", Payment: "paid", Amount: 498, Status: "complete", Reference: ref, Intent: "pi_one"}
	if settle("acct_one", s.ID, s) == nil {
		t.Fatal("wrong amount accepted")
	}
	s.Amount = 499
	if settle("acct_other", s.ID, s) == nil {
		t.Fatal("wrong seller accepted")
	}
	body, _ := json.Marshal(s)
	for range 2 {
		if e := Event("checkout.session.completed", "acct_one", body); e != nil {
			t.Fatal(e)
		}
	}
	db.Close()
	db, e = database(path)
	if e != nil {
		t.Fatal(e)
	}
	if !Owns("game", "creator", "buyer") || Owns("game", "creator", "other") {
		t.Fatal("purchase scope")
	}
	if doc, e := Original("buyer", ref); doc != "version one" || e != nil {
		t.Fatal(doc, e)
	}
	if _, e := Original("other", ref); e == nil {
		t.Fatal("foreign copy")
	}
	if r, e := Sales("creator"); e != nil || r.Count != 1 || r.Gross != 499 || r.Fees != 50 {
		t.Fatal(r, e)
	}
	if _, e := Checkout(ctx, item, "buyer"); e == nil {
		t.Fatal("repeat charge")
	}
	if e := Event("charge.refunded", "acct_one", []byte(`{"refunded":true,"payment_intent":"pi_one"}`)); e != nil {
		t.Fatal(e)
	}
	if e := Event("checkout.session.completed", "acct_one", body); e != nil || Owns("game", "creator", "buyer") {
		t.Fatal("refund reversed", e)
	}
}
