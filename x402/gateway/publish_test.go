package gateway

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"mu/internal/api"
	"mu/internal/quota"
	"mu/service/apps"
	"mu/x402/payment"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type transport func(*http.Request) (*http.Response, error)

func (t transport) RoundTrip(r *http.Request) (*http.Response, error) { return t(r) }
func TestWalletPublish(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("MU_DOMAIN", "micro.test")
	t.Setenv("X402_HOST", "m3o.test")
	const payer = "0x1234567890123456789012345678901234567890"
	t.Setenv("X402_PAY_TO", "0x2222222222222222222222222222222222222222")
	if e := quota.LoadFromTree(); e != nil {
		t.Fatal(e)
	}
	if quota.OperationCost(quota.OpAppBuild) != 39 || quota.OperationCost(quota.OpAppEdit) != 10 || quota.OperationCost(quota.OpAppCreate) != 0 {
		t.Fatal("unexpected creator pricing")
	}
	quota.Enabled = func() bool { return true }
	Configure()
	old := http.DefaultTransport
	defer func() { http.DefaultTransport = old }()
	var settles int
	success := true
	http.DefaultTransport = transport(func(r *http.Request) (*http.Response, error) {
		var req struct {
			PaymentPayload      map[string]any
			PaymentRequirements payment.PaymentRequirements
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		if req.PaymentRequirements.Amount != "50000" || req.PaymentPayload["extensions"] == nil {
			t.Fatal(req)
		}
		response := map[string]any{"isValid": true, "payer": payer}
		if strings.HasSuffix(r.URL.Path, "/settle") {
			settles++
			response = map[string]any{"success": success, "transaction": "tx-demo", "payer": payer}
		}
		b, _ := json.Marshal(response)
		return &http.Response{StatusCode: 200, Header: http.Header{"Extension-Responses": {"accepted"}}, Body: io.NopCloser(strings.NewReader(string(b)))}, nil
	})
	handler := Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/mcp" {
			api.MCPHandler(w, r)
		} else {
			api.RESTHandler(w, r)
		}
	}))
	request := func(host, path, doc string, paid bool) *httptest.ResponseRecorder {
		args := map[string]any{"name": "Test", "html": doc}
		if path == "/mcp" {
			args = map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": "apps_publish", "arguments": args}}
		}
		b, _ := json.Marshal(args)
		r := httptest.NewRequest("POST", "https://"+host+path, strings.NewReader(string(b)))
		r.Header.Set("Content-Type", "application/json")
		if paid {
			r.Header.Set("PAYMENT-SIGNATURE", base64.StdEncoding.EncodeToString([]byte(`{"x402Version":2,"payload":{"authorization":{"from":"`+payer+`"}}}`)))
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	const path = "/api/v1/apps/publish"
	const doc = "<html><body>Widget</body></html>"
	if w := request("micro.test", path, doc, false); w.Code != 404 {
		t.Fatal(w.Code)
	}
	for _, url := range []string{"/mcp", path} {
		w := request("m3o.test", url, doc, false)
		if w.Code != 402 || w.Header().Get("PAYMENT-REQUIRED") == "" || !strings.Contains(w.Body.String(), "bazaar") {
			t.Fatal(w.Code, w.Body)
		}
	}
	request("m3o.test", path, "<script>document.cookie</script>", true)
	if settles != 0 {
		t.Fatal("invalid HTML billed")
	}
	success = false
	w := request("m3o.test", path, doc, true)
	if len(apps.Public()) != 0 || settles != 1 {
		t.Fatal("settlement failure", w.Code, w.Body, settles)
	}
	success = true
	for i, url := range []string{"/mcp", path} {
		w = request("m3o.test", url, doc, true)
		if !strings.Contains(w.Body.String(), "https://micro.test/apps/") || w.Header().Get("PAYMENT-RESPONSE") == "" || settles != i+2 {
			t.Fatal(w.Code, w.Body, w.Header(), settles)
		}
	}
	list := apps.Public()
	if len(list) != 1 || list[0].AuthorID != "x402:"+payer {
		t.Fatal(list)
	}
}
