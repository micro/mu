package x402

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPublicPaymentGuide(t *testing.T) {
	t.Setenv("MU_DOMAIN", "workspace.example.org")
	t.Setenv("X402_PAY_TO", "test")
	t.Setenv("X402_HOST", "payments.example.org")
	w := httptest.NewRecorder()
	AboutHandler(w, httptest.NewRequest("GET", "/x402", nil))
	body := w.Body.String()
	for _, want := range []string{`href="/about">About</a>`, `href="/privacy">Privacy</a>`, `href="/status">Status</a>`, "Pay per call with x402", "HTTP 402", "https://payments.example.org/mcp", "https://workspace.example.org/mcp", "for wallet payments", "Use your Micro account", "Pay with a wallet", "PAYMENT-REQUIRED", `href="https://payments.example.org/endpoints"`, `href="https://payments.example.org/tools"`, "return an x402 challenge here"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(body, `href="/x402"`) || !strings.Contains(body, `<footer aria-label="Site information">`) {
		t.Error("expected the shared information footer without an x402 self-link")
	}
	if strings.Count(body, "<h1") != 1 {
		t.Error("expected a single heading")
	}
}

func TestGuideModes(t *testing.T) {
	for _, signed := range []bool{true, false} {
		for _, tc := range []struct{ host, pay, want, avoid string }{
			{"m3o.com", "", "does not accept", "m3o.com"},
			{"", "test", "same MCP address", "developer site"},
			{"micro.mu", "test", "same MCP address", "developer site"},
			{"m3o.com", "test", "dedicated developer site for wallet payments", "same MCP address"},
		} {
			t.Setenv("X402_HOST", tc.host)
			t.Setenv("X402_PAY_TO", tc.pay)
			b := workspacePaymentGuide("https://micro.mu", signed)
			if tc.pay == "" && (strings.Contains(b, "PAYMENT-REQUIRED") || strings.Contains(b, "Pay with a wallet")) {
				t.Errorf("disabled guide advertised wallet payment instructions")
			}
			if tc.pay != "" && (!strings.Contains(b, "return an x402 challenge here") || !strings.Contains(b, "without account credentials") || !strings.Contains(b, "PAYMENT-REQUIRED")) {
				t.Errorf("enabled guide did not distinguish account credentials from wallet payment")
			}
			if !strings.Contains(b, tc.want) || strings.Contains(b, tc.avoid) || strings.Contains(b, `href="/wallet"`) != signed || !strings.Contains(b, "https://micro.mu/mcp") {
				t.Errorf("unexpected guide for %+v signed in %v", tc, signed)
			}
		}
	}
}
