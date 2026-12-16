package market

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/url"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
)

func TestCommissionLifecycle(t *testing.T) {
	db, err := database(filepath.Join(t.TempDir(), "orders.db"))
	if err != nil {
		t.Fatal(err)
	}
	old, request := open, Stripe
	defer func() { open, Stripe = old, request; db.Close() }()
	open = func() (*sql.DB, error) { return db, nil }
	t.Setenv("STRIPE_SECRET_KEY", "test")
	t.Setenv("STRIPE_WEBHOOK_SECRET", "test")
	c := Commission{ID: uuid.NewString(), Buyer: "customer", Email: "buyer@example.org", Brief: "A calculator", Cents: 9900}
	posts := 0
	Stripe = func(ctx context.Context, m, path string, f url.Values, key, account string, out any) error {
		if m == "POST" {
			posts++
			if key != "studio-"+c.ID || account != "" || f.Get("metadata[mu_studio]") != c.ID || f.Get("line_items[0][price_data][unit_amount]") != "9900" || f.Get("client_reference_id") != c.ID {
				t.Fatal(f)
			}
		}
		return json.Unmarshal([]byte(`{"id":"cs_1","status":"open","url":"https://checkout.stripe.test/test"}`), out)
	}
	for range 2 {
		if _, err := CommissionCheckout(t.Context(), c, "https://micro.mu"); err != nil {
			t.Fatal(err)
		}
	}
	if posts != 1 {
		t.Fatal("duplicate checkout")
	}
	queue := func(want string) {
		rows, err := CommissionQueue(false)
		if err != nil || want == "" && len(rows) != 0 || want != "" && (len(rows) != 1 || rows[0].Stage != want) {
			t.Fatal(want, rows, err)
		}
	}
	pay := func(amount int, status string) error {
		data, _ := json.Marshal(map[string]any{"id": "cs_1", "payment_status": status, "amount_total": amount, "currency": "usd", "mode": "payment", "status": "complete", "payment_intent": "pi_1", "client_reference_id": c.ID, "metadata": map[string]string{"mu_studio": c.ID}})
		handled, err := PlatformEvent("checkout.session.completed", data)
		if !handled {
			t.Fatal("unhandled")
		}
		return err
	}
	if pay(1, "paid") == nil || pay(9900, "unpaid") != nil {
		t.Fatal("wrong payment handling")
	}
	queue("")
	if e := pay(9900, "paid"); e != nil {
		t.Fatal(e)
	}
	queue("queued")
	if AdvanceCommission(c.ID, "approve", "") == nil {
		t.Fatal("skipped review")
	}
	step := func(action, doc string) {
		if err := AdvanceCommission(c.ID, action, doc); err != nil {
			t.Fatal(action, err)
		}
	}
	step("start", "")
	step("draft", "draft 1")
	if err := pay(9900, "paid"); err != nil {
		t.Fatal(err)
	}
	queue("review")
	if order, err := CommissionFor(c.ID, c.Buyer); err != nil || order.Delivery != "" {
		t.Fatal("draft visible")
	}
	if AdvanceCommission(c.ID, "approve", "stale") == nil {
		t.Fatal("wrong draft approved")
	}
	step("approve", "draft 1")
	if _, err := CommissionFor(c.ID, "other"); err == nil {
		t.Fatal("order leak")
	}
	if RespondToBuild(c.ID, "other", "change") == nil || RespondToBuild(c.ID, c.Buyer, "change") != nil {
		t.Fatal("revision")
	}
	step("start", "")
	step("draft", "draft 2")
	step("approve", "draft 2")
	if RespondToBuild(c.ID, c.Buyer, "more") == nil || RespondToBuild(c.ID, c.Buyer, "") != nil {
		t.Fatal("revision limit")
	}
	if order, err := CommissionFor(c.ID, c.Buyer); err != nil || order.Delivery != "draft 2" || order.Stage != "complete" {
		t.Fatal(order, err)
	}
	if err := Revoke(platform, "pi_1"); err != nil {
		t.Fatal(err)
	}
	if err := pay(9900, "paid"); err != nil {
		t.Fatal(err)
	}
	queue("")
	if order, err := CommissionFor(c.ID, c.Buyer); err != nil || order.Stage != "revoked" || order.Delivery != "" {
		t.Fatal("refund replay", err)
	}
}
