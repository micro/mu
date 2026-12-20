package admin

import (
	"errors"
	"strings"
	"testing"
	"time"

	"mu/internal/app"
	"mu/internal/market"
	"mu/x402/billing"
	"mu/x402/payment"
)

func TestEconomicsRenderDistinguishesCashAndCredits(t *testing.T) {
	now := time.Date(2026, 12, 20, 13, 0, 0, 0, time.UTC)
	a := billing.EconomicActivity{
		Since: now.AddDate(0, 0, -29), AsOf: now, StarterPeriods: 1,
		StripeTopupCredits: 1000, StripeTopupCents: 900, StripeWithoutAmount: 1,
		USDCTopupCredits: 500, AppCreatorCredits: 25, AgentCreatorCredits: 40,
		ServiceUse:  billing.CreditUse{Prepaid: -1, Monthly: 40, Legacy: 2},
		ByOperation: map[string]billing.CreditUse{"<script>": {Prepaid: -1}},
	}
	days := []app.DailyCost{
		{Day: "2026-12-20", Calls: 2, CostCents: 12},
		{Day: "2026-11-21", Calls: 3, CostCents: 8},
		{Day: "2026-11-20", Calls: 100, CostCents: 900},
	}
	r := receiptTotals{count: 2, oldest: now.Add(-time.Hour), newest: now,
		kinds: []serviceTotal{
			{name: "Service", count: 1, amounts: []string{"0.01 USDC · eip155:8453"}},
			{name: "Credit top-up", count: 1, amounts: []string{"5 USDC · eip155:8453"}},
		},
	}
	body := renderEconomics(a, now.AddDate(0, 0, -29), days, r, nil, market.SalesActivity{ConnectedOrders: 2, PlatformOrders: 1, ConnectedGrossCents: 604, PlatformGrossCents: 1000, ApplicationFeeCents: 61}, nil)
	for _, want := range []string{"1 Starter · 0 Pro", "1000 credits issued · $9.00 recorded gross", "500 credits", "25 credits",
		"40 credits", "-1 prepaid · 40 monthly · 2 legacy credits", "$0.2000 · 5 records across 2 days",
		"Service", "Credit top-up", "0.01 USDC", "5 USDC", "$6.04 · 2 orders", "$10.00 · 1 orders", "$0.61", "Do not add these measures", "Not measured here", "&lt;script&gt;"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(body, "<script>") || strings.Contains(body, "$9.0000") {
		t.Fatal("unexpected unescaped input or out-of-window estimate")
	}
	a.StripeTopupCents = 0
	body = renderEconomics(a, time.Time{}, nil, receiptTotals{}, errors.New("private db path"), market.SalesActivity{}, errors.New("private sales path"))
	if !strings.Contains(body, "gross amount unavailable") || !strings.Contains(body, "Receipt data unavailable.") ||
		!strings.Contains(body, "No estimates recorded for this window") || strings.Contains(body, "private db path") || strings.Contains(body, "private sales path") || !strings.Contains(body, "Order data unavailable") {
		t.Fatal("missing data must be distinguished from zero or leaked errors")
	}
}

func TestEconomicsReceiptKindsSeparateTopups(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	req := &payment.PaymentRequirements{Network: "eip155:8453", Asset: "0x833589fCD6eDb6E08f4c7C32D4f71b54bdA02913", PayTo: "private-recipient", Amount: "10000"}
	payment.RecordSettlement(req, payment.Receipt{Kind: "Service", Transaction: "fixture-1", Payer: "private-payer", Tool: "web_search"})
	payment.RecordSettlement(req, payment.Receipt{Kind: "Service", Transaction: "fixture-1", Payer: "private-payer", Tool: "web_search"})
	req.Amount = "5000000"
	payment.RecordSettlement(req, payment.Receipt{Kind: "Credit top-up", Transaction: "fixture-2", Payer: "private-payer"})
	got, err := receiptSummary()
	if err != nil || got.count != 2 || len(got.kinds) != 2 {
		t.Fatalf("unexpected receipt aggregate: %+v, %v", got, err)
	}
	if got.kinds[0].name != "Credit top-up" || got.kinds[0].amounts[0] != "5 USDC · eip155:8453" ||
		got.kinds[1].name != "Service" || got.kinds[1].amounts[0] != "0.01 USDC · eip155:8453" {
		t.Fatalf("receipt kinds mixed: %+v", got.kinds)
	}
	now := time.Now().UTC()
	body := renderEconomics(billing.EconomicActivity{Since: now.AddDate(0, 0, -29), AsOf: now}, time.Time{}, nil, got, nil, market.SalesActivity{}, nil)
	for _, forbidden := range []string{"private-recipient", "private-payer", "fixture-1", "fixture-2"} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("unexpected private detail: %s", forbidden)
		}
	}
}
