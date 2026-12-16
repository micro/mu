package x402

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPublicPaymentGuide(t *testing.T) {
	t.Setenv("MU_DOMAIN", "workspace.example.org")
	t.Setenv("X402_HOST", "payments.example.org")
	w := httptest.NewRecorder()
	AboutHandler(w, httptest.NewRequest("GET", "/x402", nil))
	body := w.Body.String()
	for _, want := range []string{`href="/x402" aria-current="page"`, "Pay per call with x402", "HTTP 402", "https://payments.example.org/mcp", "https://workspace.example.org/mcp", "for wallet payments", "Use your Micro account", "/SKILL.md"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Count(body, "<h1") != 1 {
		t.Error("expected a single heading")
	}
}
