package wallet

import (
	"encoding/base64"
	"io"
	"net/http"
	"strings"
	"testing"

	"mu/internal/api"
	"mu/internal/service"
	"mu/service/weather"
)

func TestWalletRESTCall(t *testing.T) {
	ctx, personal := setupWallet(t)
	ctx = service.WithWalletAgent(ctx, "forecast-agent")
	var agent AddressResponse
	if err := (Server{}).Address(ctx, &AddressRequest{}, &agent); err != nil || agent.Address == personal.Address {
		t.Fatal("agent address", err)
	}
	t.Setenv("X402_HOST", "m3o.test")
	t.Setenv("X402_PAY_TO", merchant)
	if _, ok := service.SpecFor("weather"); !ok {
		if err := service.Register(weather.Spec); err != nil {
			t.Fatal(err)
		}
	}
	api.RegisterTool(api.Tool{Name: "weather_forecast", OptionalAuth: true})
	const endpoint = "https://m3o.test/api/v1/weather/forecast"
	in := CallRequest{Transport: "rest", Tool: "weather_forecast", Arguments: `{"lat":51.5,"lon":0}`, MaxCents: 1}
	old := http.DefaultTransport
	defer func() { http.DefaultTransport = old }()
	unsigned, signed := 0, 0
	target := endpoint
	http.DefaultTransport = mockTransport(func(r *http.Request) *http.Response {
		b, _ := io.ReadAll(r.Body)
		if r.URL.String() != endpoint || r.Method != "POST" || string(b) != in.Arguments || r.Header.Get("Authorization") != "" {
			t.Fatal(r.URL, string(b))
		}
		sig := r.Header.Get("Payment-Signature")
		if sig == "" {
			unsigned++
			res := response(402, "")
			res.Header.Set("Payment-Required", base64.StdEncoding.EncodeToString([]byte(`{"x402Version":2,"resource":{"url":"`+target+`"},"extensions":{"bazaar":{"info":{"input":{"method":"POST"}}}},"accepts":[{"scheme":"exact","network":"eip155:8453","asset":"`+baseUSDC+`","amount":"20000","payTo":"`+merchant+`","extra":{"name":"USD Coin","version":"2"},"maxTimeoutSeconds":60}]}`)))
			return res
		}
		signed++
		raw, _ := base64.StdEncoding.DecodeString(sig)
		if !strings.Contains(strings.ToLower(string(raw)), strings.ToLower(agent.Address)) || strings.Contains(strings.ToLower(string(raw)), strings.ToLower(personal.Address)) {
			t.Fatal("wrong signing wallet")
		}
		if !strings.Contains(string(raw), endpoint) || !strings.Contains(string(raw), `"bazaar"`) {
			t.Fatal("missing discovery context")
		}
		res := response(200, `{"forecast":"Sunny"}`)
		res.Header.Set("Payment-Response", base64.StdEncoding.EncodeToString([]byte(`{"success":true,"network":"eip155:8453","transaction":"test"}`)))
		return res
	})
	var out CallResponse
	run := func() error { return (Server{}).Call(ctx, &in, &out) }
	if run() == nil || signed != 0 {
		t.Fatal("over budget")
	}
	in.MaxCents = 2
	target = "https://m3o.test/mcp"
	if run() == nil || signed != 0 {
		t.Fatal("wrong resource")
	}
	target = endpoint
	if err := run(); err != nil || out.Transaction != "test" || out.Result != `{"forecast":"Sunny"}` || signed != 1 || unsigned != 3 {
		t.Fatal(err, out, unsigned, signed)
	}
	in.Transport = "unknown"
	if run() == nil || unsigned != 3 {
		t.Fatal("unknown transport")
	}
}
