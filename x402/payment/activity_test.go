package payment

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"mu/internal/app"
	"mu/internal/usage"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOnlySuccessfulInboundSettlementRecordsPayment(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	receipts := func() []Receipt {
		var rs []Receipt
		if err := WalkReceipts(0, 10, func(_ int64, r Receipt) error { rs = append(rs, r); return nil }); err != nil {
			t.Fatal(err)
		}
		return rs
	}
	success := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if success {
			w.Write([]byte(`{"success":true,"transaction":"audit-tx","payer":"audit-payer"}`))
		} else {
			w.Write([]byte(`{"success":false,"errorReason":"denied"}`))
		}
	}))
	defer server.Close()
	old := x402FacilitatorURL
	x402FacilitatorURL = server.URL
	defer func() { x402FacilitatorURL = old }()
	v := &Verified{host: "audit.example", path: "/mcp", operation: "search", payload: map[string]any{}, req: &PaymentRequirements{Amount: "123", Asset: "asset", Network: "network"}}
	count := func() int {
		n := 0
		for _, a := range usage.Activities(false) {
			if a.Host == "audit.example" && a.Surface == "payment" {
				n++
			}
		}
		return n
	}
	before := count()
	if _, err := v.Settle(); err == nil || count() != before || len(receipts()) != 0 {
		t.Fatal("failed settlement recorded")
	}
	v.RecordUncharged(502) // publication can fail after the facilitator call
	for _, a := range usage.PaymentActivities() {
		if a.Host == "audit.example" && a.Outcome == "work failed; not charged" {
			t.Fatal("attempted settlement described as uncharged")
		}
	}
	if events := usage.PaymentActivities(); len(events) == 0 || events[0].Outcome != "settlement unconfirmed" {
		t.Fatal("unconfirmed settlement missing")
	}
	// A new verified request that never attempts settlement can be safely
	// classified as uncharged.
	untouched := &Verified{host: "audit-uncharged.example", req: v.req}
	untouched.RecordUncharged(502)
	if events := usage.PaymentActivities(); len(events) == 0 || events[0].Outcome != "work failed; not charged" {
		t.Fatal("uncharged work failure missing")
	}
	success = true
	ctx := app.WithRequestCosts(context.Background())
	v.costs = app.RequestCosts(ctx)
	app.RecordRequestCost(ctx, app.ProviderCost{Provider: "atlascloud", Model: "test-model", Cents: 0.25, InputTokens: 100, OutputTokens: 20})
	if _, err := v.Settle(); err != nil {
		t.Fatal(err)
	}
	if count() != before+1 {
		t.Fatal("successful settlement missing")
	}
	// Outbound settlement uses settleVerified directly and must not look like income.
	if rs := receipts(); len(rs) != 1 || rs[0].Operation != "search" || rs[0].Transaction != "audit-tx" || len(rs[0].ProviderCosts) != 1 || rs[0].ProviderCosts[0].InputTokens != 100 {
		t.Fatal(rs)
	}
	v.req.Network = "outbound"
	if _, err := settleVerified(v.payload, v.req); err != nil {
		t.Fatal(err)
	}
	if count() != before+1 || len(receipts()) != 1 {
		t.Fatal("outbound payment recorded as inbound")
	}
}

func TestBazaarStatus(t *testing.T) {
	for _, s := range []string{"processing", "rejected", "success"} {
		h := base64.StdEncoding.EncodeToString([]byte(`{"bazaar":{"status":"` + s + `"}}`))
		if got := bazaarStatus(h); got != s {
			t.Fatal(got)
		}
	}
	if bazaarStatus("") != "missing" || bazaarStatus("%%%") != "invalid" || bazaarStatus("e30=") != "unknown" {
		t.Fatal("unexpected diagnostic")
	}
}

func TestPaymentStageMetadata(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("X402_HOST", "audit-stage.example")
	t.Setenv("X402_PAY_TO", "0x2222222222222222222222222222222222222222")
	t.Setenv("X402_NETWORK", "eip155:8453")
	t.Setenv("X402_VERSION", "2")
	t.Setenv("X402_ASSETS", "USDC,EURC")
	r := httptest.NewRequest("POST", "https://audit-stage.example/mcp?secret=hidden", nil)
	r.Header.Set("Referer", "https://agentic.market/example?token=hidden-referrer")
	r.Header.Set("User-Agent", "example-client/1")
	r = WithMCPTool(WithHostMinimum(r), "weather_forecast")
	w := httptest.NewRecorder()
	if !WritePaymentRequired(w, "weather", "https://audit-stage.example/mcp", r, "") || w.Code != 402 {
		t.Fatal(w.Code, w.Body.String())
	}
	r.Header.Set(HeaderPaymentV2, "invalid-signature-secret")
	if _, err := Verify(r, "weather", "https://audit-stage.example/mcp"); err == nil {
		t.Fatal("invalid signature accepted")
	}
	events := usage.PaymentActivities()
	var stage, rejected *usage.Activity
	for _, a := range events {
		if a.Host != "audit-stage.example" {
			continue
		}
		switch a.Outcome {
		case "challenge":
			stage = &a
		case "verification rejected":
			rejected = &a
		}
	}
	if stage == nil || rejected == nil || stage.Tool != "weather_forecast" || stage.Path != "/mcp" || stage.ReferrerHost != "agentic.market" || stage.Price != "0.01 USDC or 0.01 EURC" || rejected.Price != "" {
		t.Fatalf("events: %+v %+v", stage, rejected)
	}
	raw, _ := json.Marshal(events)
	for _, secret := range []string{"hidden-referrer", "invalid-signature-secret", "?secret="} {
		if strings.Contains(string(raw), secret) {
			t.Fatal("request secrets persisted")
		}
	}
}
