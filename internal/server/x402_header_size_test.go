package server

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"mu/internal/quota"
	"mu/internal/service"
	"mu/internal/tool"
	textservice "mu/service/text"
	"mu/service/weather"
	host402 "mu/x402"
	"mu/x402/gateway"
)

func TestPaymentChallengeHeaderSizes(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("MU_DOMAIN", "micro.test")
	t.Setenv("X402_HOST", "m3o.test")
	t.Setenv("X402_PAY_TO", "0x2222222222222222222222222222222222222222")
	t.Setenv("X402_NETWORK", "eip155:8453")
	t.Setenv("X402_VERSION", "2")
	if err := quota.LoadFromTree(); err != nil {
		t.Fatal(err)
	}
	old := quota.Enabled
	defer func() { quota.Enabled = old }()
	quota.Enabled = func() bool { return true }
	gateway.Configure()
	for _, spec := range []service.Spec{textservice.Spec, weather.Spec} {
		if _, ok := service.SpecFor(spec.Name); !ok {
			if err := service.Register(spec); err != nil {
				t.Fatal(err)
			}
		}
	}
	tool.DeriveTools()
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		setSecurityHeaders(w)
		host402.Handler(w, r)
	})
	for _, path := range []string{"/api/v1/text/translate", "/api/v1/weather/forecast"} {
		r := httptest.NewRequest(http.MethodPost, "https://m3o.test"+path, strings.NewReader("{}"))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != http.StatusPaymentRequired || w.Header().Get("PAYMENT-REQUIRED") == "" {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		var headers bytes.Buffer
		if err := w.Header().Write(&headers); err != nil {
			t.Fatal(err)
		}
		t.Logf("%s: payment challenge %d bytes; total recorded headers %d bytes", path, len(w.Header().Get("PAYMENT-REQUIRED")), headers.Len())
		if headers.Len()+100 > 4096 {
			t.Fatalf("%s challenge larger than a 4 KiB proxy response header buffer: %d", path, headers.Len())
		}
		if w.Header().Get("M3O-Discovery") == "" || !strings.Contains(w.Body.String(), `"bazaar"`) {
			t.Fatal("payment discovery metadata missing")
		}
	}
}
