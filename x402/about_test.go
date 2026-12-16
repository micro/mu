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
	for _, want := range []string{`href="/x402" aria-current="page"`, "Pay per call with x402", "HTTP 402", "https://payments.example.org/mcp", "https://workspace.example.org/mcp", "for wallet payments", "Use your Micro account", `target="_blank"`} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %s", want)
		}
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
			{"m3o.com", "test", "M3O is our separate developer site", "same MCP address"},
		} {
			t.Setenv("X402_HOST", tc.host)
			t.Setenv("X402_PAY_TO", tc.pay)
			b := workspacePaymentGuide("https://micro.mu", signed)
			if !strings.Contains(b, tc.want) || strings.Contains(b, tc.avoid) || strings.Contains(b, `href="/wallet"`) != signed || !strings.Contains(b, "https://micro.mu/mcp") {
				t.Errorf("unexpected guide for %+v signed in %v", tc, signed)
			}
		}
	}
}
