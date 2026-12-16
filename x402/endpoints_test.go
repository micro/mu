package x402

import (
	"mu/internal/quota"
	"mu/internal/service"
	"mu/internal/tool"
	"mu/service/weather"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPaidDirectoryAndSkill(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("X402_HOST", "m3o.test")
	t.Setenv("MU_DOMAIN", "micro.test")
	t.Setenv("X402_PAY_TO", "0x2222222222222222222222222222222222222222")
	old := quota.Enabled
	defer func() { quota.Enabled = old }()
	quota.Enabled = func() bool { return true }
	if err := quota.LoadFromTree(); err != nil {
		t.Fatal(err)
	}
	if _, ok := service.SpecFor(weather.Spec.Name); !ok {
		if err := service.Register(weather.Spec); err != nil {
			t.Fatal(err)
		}
	}
	tool.DeriveTools()
	get := func(path string) string {
		r := httptest.NewRequest("GET", "https://m3o.test"+path, nil)
		r.Header.Set("Accept", "text/html")
		w := httptest.NewRecorder()
		Handler(w, r)
		if w.Code != 200 {
			t.Fatal(path, w.Code)
		}
		return w.Body.String()
	}
	const url = "https://m3o.test/api/v1/weather/forecast"
	for _, path := range []string{"/endpoints", "/SKILL.md", "/llms.txt"} {
		body := get(path)
		if !strings.Contains(body, url) || strings.Contains(body, "/api/v1/wallet/") {
			t.Fatal(path, body)
		}
	}
	for _, s := range []string{"Copy URL", "Copy command", "51.5074", "https://api.cdp.coinbase.com/platform/v2/x402/validate"} {
		if !strings.Contains(get("/endpoints"), s) {
			t.Fatal(s)
		}
	}
	if !strings.Contains(get("/"), "/endpoints") || !strings.Contains(get("/SKILL.md"), "PAYMENT-SIGNATURE") {
		t.Fatal("missing agent setup")
	}
	w := httptest.NewRecorder()
	AboutHandler(w, httptest.NewRequest("GET", "https://micro.test/x402", nil))
	for _, e := range paidEndpoints(httptest.NewRequest("GET", "https://m3o.test/endpoints", nil)) {
		if !strings.Contains(w.Body.String(), e.URL) || !strings.Contains(w.Body.String(), e.Price) {
			t.Fatal("missing Micro listing", e.Name)
		}
	}
	const detail = "/tools/weather_forecast"
	for _, want := range []string{url, "weather_forecast", "51.5074", "tools/call", "PAYMENT-SIGNATURE", "$0.01 / call", "More from Weather"} {
		if !strings.Contains(get(detail), want) {
			t.Errorf("weather example missing %s", want)
		}
	}
	t.Setenv("X402_PAY_TO", "")
	for _, path := range []string{"/", "/api", detail} {
		if strings.Contains(get(path), "example-pay") {
			t.Errorf("disabled payment demo on %s", path)
		}
	}
	for _, path := range []string{"/endpoints", "/SKILL.md"} {
		if strings.Contains(get(path), url) {
			t.Fatal("advertised disabled payment", path)
		}
	}
}
