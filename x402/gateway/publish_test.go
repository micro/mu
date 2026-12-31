package gateway

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/x402-foundation/x402/go/extensions/bazaar"

	"mu/internal/api"
	"mu/internal/auth"
	"mu/internal/quota"
	"mu/internal/service"
	"mu/internal/tool"
	"mu/service/apps"
	"mu/service/wallet"
	"mu/x402/payment"
)

type transport func(*http.Request) (*http.Response, error)

func (t transport) RoundTrip(r *http.Request) (*http.Response, error) { return t(r) }
func TestWalletPublish(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("MU_DOMAIN", "micro.test")
	t.Setenv("X402_HOST", "m3o.test")
	payer := "0x1234567890123456789012345678901234567890"
	t.Setenv("X402_PAY_TO", "")
	if e := quota.LoadFromTree(); e != nil {
		t.Fatal(e)
	}
	if quota.OperationCost(quota.OpAppBuild) != 100 || quota.OperationCost(quota.OpAppEdit) != 10 || quota.OperationCost(quota.OpAppCreate) != 0 {
		t.Fatal("unexpected creator pricing")
	}
	quota.Enabled = func() bool { return true }
	quota.Record = func(string, string) {}
	Configure()
	if err := service.Register(apps.Spec); err != nil {
		t.Fatal(err)
	}
	if err := service.Register(wallet.Spec); err != nil {
		t.Fatal(err)
	}
	tool.DeriveTools()
	toolList := httptest.NewRecorder()
	api.MCPHandler(toolList, httptest.NewRequest("POST", "https://micro.test/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)))
	for _, name := range []string{"wallet_call", "wallet_fetch", "wallet_send", "wallet_discover"} {
		tinfo, ok := api.ToolByName(name)
		if !ok || !tinfo.AccountOnly || service.ChangingTool(name) != (name != "wallet_discover") || !strings.Contains(toolList.Body.String(), name) {
			t.Fatalf("missing wallet MCP registration or wrong access for %s: %d", name, toolList.Code)
		}
	}
	if !service.ChangingTool("apps_publish") || !api.HasTool("apps_publish") {
		t.Fatal("missing Publish write metadata")
	}
	t.Setenv("X402_PAY_TO", "0x2222222222222222222222222222222222222222")
	old := http.DefaultTransport
	defer func() { http.DefaultTransport = old }()
	var settles int
	tx := "tx-demo"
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
			response = map[string]any{"success": success, "network": "eip155:8453", "transaction": tx, "payer": payer}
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
	var token string
	request := func(host, path, doc string, paid bool) *httptest.ResponseRecorder {
		args := map[string]any{"name": "Test", "html": doc}
		if path == "/mcp" {
			args = map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": "apps_publish", "arguments": args}}
		}
		b, _ := json.Marshal(args)
		r := httptest.NewRequest("POST", "https://"+host+path, strings.NewReader(string(b)))
		r.Header.Set("Content-Type", "application/json")
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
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
	get := httptest.NewRecorder()
	handler.ServeHTTP(get, httptest.NewRequest("GET", "https://m3o.test"+path, nil))
	if get.Code != 405 {
		t.Fatal(get.Code, get.Body)
	}
	probe := httptest.NewRecorder()
	handler.ServeHTTP(probe, httptest.NewRequest("POST", "https://m3o.test"+path, nil))
	if probe.Code != 402 || settles != 0 {
		t.Fatal(probe.Code, probe.Body)
	}
	raw, err := base64.StdEncoding.DecodeString(probe.Header().Get("PAYMENT-REQUIRED"))
	if err != nil {
		t.Fatal(err)
	}
	var challenge struct {
		X402Version int
		Accepts     []payment.PaymentRequirements
		Extensions  struct{ Bazaar bazaar.DiscoveryExtension }
	}
	if err := json.Unmarshal(raw, &challenge); err != nil {
		t.Fatal(err)
	}
	if challenge.X402Version != 2 || len(challenge.Accepts) == 0 {
		t.Fatal(string(raw))
	}
	offer := challenge.Accepts[0]
	if offer.Scheme != "exact" || offer.Network != "eip155:8453" || !strings.EqualFold(offer.Asset, "0x833589fCD6eDb6E08f4c7C32D4f71b54bdA02913") || offer.Amount != "50000" || offer.PayTo != "0x2222222222222222222222222222222222222222" {
		t.Fatal(offer)
	}
	ext := challenge.Extensions.Bazaar
	if check := bazaar.ValidateDiscoveryExtension(ext); !check.Valid {
		t.Fatal(check.Errors)
	}
	input, ok := ext.Info.Input.(bazaar.BodyInput)
	if !ok || input.Method != bazaar.MethodPOST || input.BodyType != bazaar.BodyTypeJSON {
		t.Fatal(ext.Info.Input)
	}
	if ext.Info.Output == nil || ext.Info.Output.Type != "json" || ext.Info.Output.Example == nil {
		t.Fatal(string(raw))
	}
	for _, url := range []string{"/mcp", path} {
		w := request("m3o.test", url, doc, false)
		if w.Code != 402 || w.Header().Get("PAYMENT-REQUIRED") == "" || !strings.Contains(w.Body.String(), "bazaar") {
			t.Fatal(w.Code, w.Body)
		}
	}
	auth.SetAccountForTest(&auth.Account{ID: "read-only-user", Approved: true})
	defer auth.RemoveAccountForTest("read-only-user")
	_, reader, err := auth.CreateToken("read-only-user", "reader", []string{"read", auth.ScopePrefix + "apps"}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	token = reader
	if denied := request("m3o.test", path, doc, true); !strings.Contains(denied.Body.String(), "does not allow write") || settles != 0 {
		t.Fatal("read-only token", denied.Code, denied.Body)
	}
	token = ""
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
		if url == path {
			// Check the real REST envelope against the same schema agents receive.
			ext.Info.Output.Example = nil
			if err := json.Unmarshal(w.Body.Bytes(), &ext.Info.Output.Example); err != nil {
				t.Fatal(err)
			}
			if check := bazaar.ValidateDiscoveryExtension(ext); !check.Valid {
				t.Fatal(check.Errors)
			}
		}
		if !strings.Contains(w.Body.String(), "https://micro.test/apps/") || w.Header().Get("PAYMENT-RESPONSE") == "" || settles != i+2 {
			t.Fatal(w.Code, w.Body, w.Header(), settles)
		}
	}
	if list := apps.Public(); len(list) != 0 {
		t.Fatal("wallet publication entered public catalogue", list)
	}
	var published struct {
		Data struct {
			Slug string `json:"slug"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &published); err != nil || published.Data.Slug == "" {
		t.Fatal("missing published slug", w.Body.String(), err)
	}
	app := apps.GetApp(published.Data.Slug)
	if app == nil || app.AuthorID != "x402:"+payer || app.Public || !app.Unlisted {
		t.Fatal("wallet publication is not an unlisted share link", app)
	}
	bw, err := wallet.EnsureFor("test-buyer")
	if err != nil {
		t.Fatal(err)
	}
	payer = bw.Address
	tx = "tx-wallet"
	facilitator := http.DefaultTransport
	http.DefaultTransport = transport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "m3o.test" {
			return facilitator.RoundTrip(r)
		}
		if r.URL.Path != "/mcp" || r.Header.Get("Authorization") != "" {
			t.Fatal("unexpected outbound request")
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)

		return w.Result(), nil
	})
	ctx := service.WithAccount(t.Context(), "test-buyer")
	var out wallet.CallResponse
	in := &wallet.CallRequest{Tool: "apps_publish", Arguments: `{"name":"Widget","html":"<html><body>Widget</body></html>"}`}
	if (wallet.Server{}).Call(ctx, in, &out) == nil {
		t.Fatal("no confirmation")
	}
	in.MaxCents = 4
	if (wallet.Server{}).Call(ctx, in, &out) == nil || settles != 3 {
		t.Fatal("price cap")
	}
	in.MaxCents = 5
	if (wallet.Server{}).Call(t.Context(), in, &out) == nil {
		t.Fatal("anonymous call")
	}
	if err := (wallet.Server{}).Call(ctx, in, &out); err != nil {
		t.Fatal(err)
	}
	if settles != 4 || out.Transaction != "tx-wallet" || out.Payer != payer || !strings.Contains(out.Result, "https://micro.test/apps/") {
		t.Fatal(out, settles)
	}
}
