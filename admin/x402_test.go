package admin

import (
	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/usage"
	"mu/x402/payment"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestReceiptOutput(t *testing.T) {
	for _, path := range []string{"/admin/x402", "/admin/x402?format=csv"} {
		w := httptest.NewRecorder()
		X402Handler(w, httptest.NewRequest("GET", path, nil))
		if w.Code == 200 || strings.Contains(w.Body.String(), "amount_atomic") {
			t.Fatal(w.Code)
		}
	}
	r := payment.Receipt{Operation: "<script>", Host: "=1+2", Atomic: "123", Symbol: "USDC", Decimals: 6}
	var b strings.Builder
	writeReceipt(&b, r)
	if strings.Contains(b.String(), "<script>") || !strings.Contains(b.String(), "0.000123 USDC") || receiptFields(r)[3] != "'=1+2" {
		t.Fatal(b.String())
	}
}

func TestX402AdminOverviewAndSourceFilter(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, a := range []*auth.Account{{ID: "x402-audit-admin", Admin: true, Approved: true}, {ID: "x402-audit-person", Approved: true}} {
		auth.SetAccountForTest(a)
		defer auth.RemoveAccountForTest(a.ID)
	}
	as, _ := auth.CreateSession("x402-audit-admin")
	us, _ := auth.CreateSession("x402-audit-person")
	defer auth.EndSession(as.Token)
	defer auth.EndSession(us.Token)
	req := &payment.PaymentRequirements{Network: "eip155:8453", PayTo: "receiver", Asset: "0x833589fCD6eDb6E08f4c7C32D4f71b54bdA02913", Amount: "10000"}
	payment.RecordSettlement(req, payment.Receipt{Host: "m3o.example", Tool: "weather_forecast", Operation: "weather", Payer: "payer-test", Transaction: "test-tx", ReferrerHost: "router.example", DiscoverySource: "agentic.market", DiscoveryVia: "router.example, client.example", DiscoveryMethod: "extension", ProviderCosts: []app.ProviderCost{{Provider: "fixture", Cents: 0.25, InputTokens: 100, OutputTokens: 20}}})
	payment.RecordSettlement(req, payment.Receipt{Host: "m3o.example", Tool: "weather_forecast", Operation: "weather", Payer: "payer-test", Transaction: "test-tx"})
	usage.RecordActivity(usage.Activity{Surface: "x402", PaymentMethod: "x402", Outcome: "challenge", Tool: "weather_forecast", Price: "0.01 USDC", ReferrerHost: "router.example", DiscoverySource: "agentic.market", DiscoveryVia: "router.example, client.example", DiscoveryMethod: "header", Host: "m3o.example"})
	for _, fixture := range []struct {
		path   string
		handle http.HandlerFunc
		want   []string
	}{
		{"/admin/x402", X402Handler, []string{"weather_forecast", "0.01 USDC", "agentic.market", "1 settlements", "payer-test", "Recent request stages", "Receipts by discovery source", "agentic.market (reported)", "router.example, client.example", "$0.0075 (75.0%)", "100 input / 20 output tokens"}},
		{"/admin/x402?format=csv", X402Handler, []string{"reported_referrer", "weather_forecast", "test-tx", "discovery_source,discovery_via,discovery_method", "router.example, client.example"}},
		{"/admin/log?tab=x402", LogHandler, []string{"Payment stages", "Technical messages", "weather_forecast"}},
		{"/admin/activity?surface=x402", ErrorsHandler, []string{"weather_forecast", "agentic.market", "selected>x402", "router.example, client.example"}},
		{"/admin/traffic", TrafficHandler, []string{"x402 requests and receipts", "Provider spend", "Last 24 hours", "Agent run health", "Economics", "Credit top-up receipts may also appear as credit issuance"}},
	} {
		for _, token := range []string{as.Token, us.Token} {
			r := httptest.NewRequest("GET", fixture.path, nil)
			r.AddCookie(&http.Cookie{Name: "session", Value: token})
			w := httptest.NewRecorder()
			fixture.handle(w, r)
			if token == us.Token {
				if w.Code != 403 || strings.Contains(w.Body.String(), "payer-test") {
					t.Fatal(fixture.path, w.Code)
				}
				continue
			}
			if w.Code != 200 {
				t.Fatal(fixture.path, w.Code)
			}
			if fixture.path == "/admin/traffic" && w.Header().Get("Cache-Control") != "private, no-store" {
				t.Fatal("economic report must not be cached")
			}
			for _, want := range fixture.want {
				if !strings.Contains(w.Body.String(), want) {
					t.Fatalf("%s missing %q", fixture.path, want)
				}
			}
		}
	}
}

func TestSpendEscapesProviderMetadata(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	app.RecordUsage("<script>", "<b>", 1, map[string]any{"value": "<img>"})
	body := spendCard()
	if strings.Contains(body, "<script>") || strings.Contains(body, "<img>") || !strings.Contains(body, "&lt;img&gt;") {
		t.Fatal("provider metadata not escaped")
	}
}

func TestX402SettingsGrouped(t *testing.T) {
	want := map[string]bool{"X402_HOST": false, "X402_PAY_TO": false, "X402_NETWORK": false, "X402_VERSION": false, "X402_SERVERS": false}
	for _, g := range settingGroups {
		for _, key := range g.Vars {
			if !strings.HasPrefix(key, "X402_") {
				continue
			}
			seen, ok := want[key]
			if !ok || seen || g.Name != "x402" {
				t.Fatalf("unexpected x402 configuration field %s in %s", key, g.Name)
			}
			want[key] = true
		}
	}
	for k, seen := range want {
		if !seen {
			t.Fatalf("missing %s", k)
		}
	}
}
