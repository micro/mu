package payment

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/xeipuuv/gojsonschema"
	"mu/internal/usage"
)

func TestAttributionHostAndTrail(t *testing.T) {
	for _, invalid := range []string{"https://agentic.market/path?secret=token", "a@b.com", "127.0.0.1", "[::1]", "a.internal", "a.local", "localhost", "a.b:80", "a b.com", "a..com", "a.-bad.com", strings.Repeat("a", 256) + ".com"} {
		if got := discoveryHost(invalid); got != "" {
			t.Fatalf("accepted %q", invalid)
		}
	}
	if got := discoveryHost(" Agentic.Market. "); got != "agentic.market" {
		t.Fatal(got)
	}
	if got := discoveryTrail([]string{"a.example", "b.example"}); got != "a.example, b.example" {
		t.Fatal(got)
	}
	if got := discoveryTrail([]string{"a.example", "https://b.example/private"}); got != "" {
		t.Fatal(got)
	}
	if got := discoveryTrail([]string{"a.example", "b.example", "c.example", "d.example", "e.example"}); got != "" {
		t.Fatal(got)
	}
	decl := attributionDeclaration()
	info := decl["info"].(map[string]any)
	for _, add := range []bool{false, true} {
		if add {
			info["source"] = "agentic.market"
			info["via"] = []string{"router.example"}
		}
		valid, err := gojsonschema.Validate(gojsonschema.NewGoLoader(decl["schema"]), gojsonschema.NewGoLoader(info))
		if err != nil || !valid.Valid() {
			t.Fatalf("invalid extension info: %v %v", err, valid)
		}
	}
}

func TestOptionalAttributionAndFacilitatorIsolation(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("X402_HOST", "attribution.example")
	t.Setenv("MU_DOMAIN", "micro.example")
	t.Setenv("X402_PAY_TO", "0x2222222222222222222222222222222222222222")
	t.Setenv("X402_NETWORK", "eip155:8453")
	t.Setenv("X402_VERSION", "2")
	const endpoint = "https://attribution.example/api/v1/weather/forecast"
	const payer = "0x3333333333333333333333333333333333333333"
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		raw, _ := json.Marshal(body)
		for _, private := range []string{attributionExtension, "agentic.market", "router.example", "hidden-secret"} {
			if strings.Contains(string(raw), private) {
				t.Errorf("attribution forwarded: %s", private)
			}
		}
		calls++
		if strings.HasSuffix(r.URL.Path, "/verify") {
			w.Write([]byte(`{"isValid":true}`))
			return
		}
		w.Write([]byte(`{"success":true,"transaction":"attr-` + string(rune('a'+calls)) + `","payer":"` + payer + `"}`))
	}))
	defer server.Close()
	old := x402FacilitatorURL
	x402FacilitatorURL = server.URL
	defer func() { x402FacilitatorURL = old }()
	for _, mode := range []string{"legacy", "headers", "extension", "conflict", "invalid", "via-only", "v1"} {
		t.Run(mode, func(t *testing.T) {
			if mode == "v1" {
				t.Setenv("X402_VERSION", "1")
				t.Setenv("X402_NETWORK", "base")
			}
			r := WithHostMinimum(httptest.NewRequest("POST", endpoint, nil))
			w := httptest.NewRecorder()
			if !WritePaymentRequired(w, "weather", endpoint, r, "") || w.Code != 402 || w.Header().Get(HeaderDiscoveryHint) == "" {
				t.Fatal(w.Code, w.Body)
			}
			var challenge map[string]any
			if err := json.Unmarshal(w.Body.Bytes(), &challenge); err != nil {
				t.Fatal(err)
			}
			extensions, _ := challenge["extensions"].(map[string]any)
			if mode == "v1" {
				if extensions[attributionExtension] != nil || w.Header().Get("PAYMENT-REQUIRED") != "" {
					t.Fatal("v1 format changed")
				}
			} else if extensions[attributionExtension] == nil || w.Header().Get("PAYMENT-REQUIRED") == "" {
				t.Fatal("v2 hint missing")
			}
			payload := map[string]any{"x402Version": x402Ver(), "payload": map[string]any{"authorization": map[string]any{"from": payer}}}
			source, via, method := "", "", ""
			switch mode {
			case "headers", "v1":
				r.Header.Set(HeaderDiscoverySource, "agentic.market")
				r.Header.Set(HeaderDiscoveryVia, "router.example, client.example")
				source, via, method = "agentic.market", "router.example, client.example", "header"
			case "via-only":
				r.Header.Set(HeaderDiscoveryVia, "router.example")
				via, method = "router.example", "header"
			case "extension", "conflict":
				ext := extensions[attributionExtension].(map[string]any)
				info := ext["info"].(map[string]any)
				info["source"] = "agentic.market"
				info["via"] = []string{"router.example"}
				payload["extensions"] = extensions
				source, via, method = "agentic.market", "router.example", "extension"
				if mode == "conflict" {
					r.Header.Set(HeaderDiscoverySource, "another.example")
					source, via, method = "another.example", "", "header"
				}
			case "invalid":
				r.Header.Set(HeaderDiscoverySource, "https://site.example?q=hidden-secret")
				r.Header.Set(HeaderDiscoveryVia, "bad.example, bad/path")
				payload["extensions"] = map[string]any{attributionExtension: map[string]any{"info": map[string]any{"source": "https://site.example/hidden-secret", "via": []string{"private.local"}}}}
			}
			raw, _ := json.Marshal(payload)
			header := HeaderPaymentV2
			if mode == "v1" {
				header = HeaderPaymentV1
			}
			r.Header.Set(header, base64.StdEncoding.EncodeToString(raw))
			v, err := Verify(r, "weather", endpoint)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := v.Settle(); err != nil {
				t.Fatal(err)
			}
			a := usage.PaymentActivities()[0]
			if a.DiscoverySource != source || a.DiscoveryVia != via || a.DiscoveryMethod != method {
				t.Fatalf("stage %v", a)
			}
			var receipt Receipt
			if err := WalkReceipts(0, 1, func(_ int64, r Receipt) error { receipt = r; return nil }); err != nil {
				t.Fatal(err)
			}
			if receipt.DiscoverySource != source || receipt.DiscoveryVia != via || receipt.DiscoveryMethod != method {
				t.Fatalf("receipt %+v", receipt)
			}
		})
	}
}
