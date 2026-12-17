package gateway

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/x402-foundation/x402/go/extensions/bazaar"

	"mu/internal/api"
	"mu/internal/quota"
	"mu/internal/service"
	"mu/internal/tool"
	"mu/service/chat"
	"mu/service/islam"
	"mu/service/transit"
	"mu/service/weather"
	"mu/x402/payment"
)

func TestRESTDiscovery(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("MU_DOMAIN", "micro.test")
	t.Setenv("X402_HOST", "m3o.test")
	t.Setenv("X402_PAY_TO", "0x2222222222222222222222222222222222222222")
	if err := quota.LoadFromTree(); err != nil {
		t.Fatal(err)
	}
	oldEnabled := quota.Enabled
	defer func() { quota.Enabled = oldEnabled }()
	quota.Enabled = func() bool { return true }
	Configure()
	if err := service.Register(weather.Spec); err != nil {
		t.Fatal(err)
	}
	tool.DeriveTools()
	handler := Handler(http.HandlerFunc(api.RESTHandler))
	const base = "https://m3o.test/api/v1/weather/"
	const op = quota.OpWeatherForecast
	const payer = "0x1234567890123456789012345678901234567890"
	call := func(method, url, body string, paid bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, url, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if paid {
			r.Header.Set("PAYMENT-SIGNATURE", base64.StdEncoding.EncodeToString([]byte(`{"x402Version":2,"payload":{"authorization":{"from":"`+payer+`"}},"extensions":{"bazaar":{"info":"spoofed"}}}`)))
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	type envelope struct {
		Resource   struct{ URL, Description string }
		Extensions struct{ Bazaar bazaar.DiscoveryExtension }
	}
	challenge := func(method, url string) envelope {
		w := call(method, url, `{"place":"private-value"}`, false)
		if w.Code != 402 {
			t.Fatal(w.Code, w.Body)
		}
		b, err := base64.StdEncoding.DecodeString(w.Header().Get("PAYMENT-REQUIRED"))
		if err != nil || strings.Contains(string(b), "private-value") {
			t.Fatal(err, string(b))
		}
		var e envelope
		if err := json.Unmarshal(b, &e); err != nil {
			t.Fatal(err)
		}
		if result := bazaar.ValidateDiscoveryExtension(e.Extensions.Bazaar); !result.Valid {
			t.Fatal(result.Errors)
		}
		return e
	}
	get := challenge("GET", base+"forecast?lat=1&lon=2")
	q, ok := get.Extensions.Bazaar.Info.Input.(bazaar.QueryInput)
	if !ok || q.Method != "GET" || q.QueryParams["lat"] != 51.5074 || get.Resource.URL != base+"forecast" {
		t.Fatal(get)
	}
	post := challenge("POST", base+"lookup")
	b, ok := post.Extensions.Bazaar.Info.Input.(bazaar.BodyInput)
	if !ok || b.Method != "POST" || b.Body.(map[string]any)["place"] != "London, UK" || post.Resource.Description == get.Resource.Description {
		t.Fatal(post)
	}
	for _, host := range []string{"micro.test", "other.test"} {
		w := call("GET", "https://"+host+"/api/v1/weather/lookup", "", false)
		if strings.Contains(w.Body.String(), "bazaar") {
			t.Fatal(host, w.Body)
		}
	}
	for _, tool := range []api.Tool{{Name: "weather_private", AccountOnly: true, WalletOp: op}, {Name: "weather_admin", OperatorOnly: true, WalletOp: op}} {
		api.RegisterTool(tool)
		if _, ext := restListing("/api/v1/"+strings.Replace(tool.Name, "_", "/", 1), "POST", tool.WalletOp); ext != nil {
			t.Fatal(tool.Name)
		}
	}

	for _, t1 := range []api.Tool{{Name: "weather_free", WalletOp: quota.OpWebFetch}, {Name: "weather_basic"}} {
		api.RegisterTool(t1)
		path := strings.TrimPrefix(t1.Name, "weather_")
		challenge("POST", base+path)
		w := call("POST", base+path, "{}", false)
		if !strings.Contains(w.Body.String(), `"amount":"10000"`) {
			t.Fatal(w.Body)
		}
		if w := call("POST", strings.Replace(base, "m3o.test", "micro.test", 1)+path, "{}", false); w.Code == 402 {
			t.Fatal("primary host charged", w.Body)
		}
	}
	paths := PaidRESTPaths()
	if !slices.Contains(paths, "/api/v1/weather/forecast") || !slices.Contains(paths, "/api/v1/weather/lookup") {
		t.Fatal(paths)
	}
	for _, path := range paths {
		if strings.HasSuffix(path, "/admin") || strings.HasSuffix(path, "/private") {
			t.Fatal(path)
		}
	}
	// Exercise the real REST and payment gates without an external weather provider.
	const endpoint = base + "sample"
	api.RegisterToolWithCall(api.Tool{Name: "weather_sample", Description: "Sample forecast", WalletOp: op, OptionalAuth: true, Params: []api.ToolParam{{Name: "place", Type: "string", Required: true}}}, func(_ context.Context, args map[string]any, id string) (string, error) {
		if id != "x402:"+payer {
			t.Fatal(id)
		}
		return "Sunny", nil
	})
	want := challenge("POST", endpoint)
	old := http.DefaultTransport
	defer func() { http.DefaultTransport = old }()
	var calls []string
	http.DefaultTransport = transport(func(r *http.Request) (*http.Response, error) {
		var req struct{ PaymentPayload envelope }
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		got, _ := json.Marshal(req.PaymentPayload)
		expected, _ := json.Marshal(want)
		if string(got) != string(expected) {
			t.Fatal(string(got), string(expected))
		}
		calls = append(calls, r.URL.Path)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"isValid":true,"success":true,"payer":"` + payer + `","transaction":"test"}`))}, nil
	})
	w := call("POST", endpoint, "{}", true)
	if w.Code < 400 || len(calls) != 1 || !strings.HasSuffix(calls[0], "/verify") {
		t.Fatal(w.Code, w.Body, calls)
	}
	w = call("POST", endpoint, `{"place":"private-value"}`, true)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Sunny") || len(calls) != 3 || !strings.HasSuffix(calls[1], "/verify") || !strings.HasSuffix(calls[2], "/settle") || w.Header().Get("PAYMENT-RESPONSE") == "" {
		t.Fatal(w.Code, w.Body, calls)
	}
}

func TestMCPDiscoverySharedPrice(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("MU_DOMAIN", "micro.test")
	t.Setenv("X402_HOST", "m3o.test")
	t.Setenv("X402_PAY_TO", "0x2222222222222222222222222222222222222222")
	if err := quota.LoadFromTree(); err != nil {
		t.Fatal(err)
	}
	oldEnabled, oldTransport := quota.Enabled, http.DefaultTransport
	defer func() { quota.Enabled = oldEnabled; http.DefaultTransport = oldTransport }()
	quota.Enabled = func() bool { return true }
	Configure()
	if err := service.Register(weather.Spec); err != nil {
		t.Fatal(err)
	}
	tool.DeriveTools()
	const endpoint = "https://m3o.test/mcp"
	api.RegisterTool(api.Tool{Name: "weather_minimum", Description: "Minimum price", WalletOp: quota.OpWebFetch})
	for _, name := range []string{"weather_lookup", "weather_forecast", "weather_minimum"} {
		var expected string
		var calls []string
		http.DefaultTransport = transport(func(r *http.Request) (*http.Response, error) {
			var req struct{ PaymentPayload map[string]any }
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Fatal(err)
			}
			got, _ := json.Marshal([]any{req.PaymentPayload["resource"], req.PaymentPayload["extensions"]})
			if string(got) != expected {
				t.Fatal(name, string(got), expected)
			}
			calls = append(calls, r.URL.Path)
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"isValid":true,"success":true,"payer":"0x3333333333333333333333333333333333333333","transaction":"test"}`))}, nil
		})
		h := Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if name != "weather_minimum" {
				if _, err := payment.Verify(r, api.ToolWalletOp(name), r.URL.Path); err != nil {
					t.Fatal(err)
				}
			}
			w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"content":[]}}`))
		}))
		call := func(paid bool) *httptest.ResponseRecorder {
			r := httptest.NewRequest("POST", endpoint, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"`+name+`","arguments":{"place":"private-value"}}}`))
			r.Header.Set("Content-Type", "application/json")
			if paid {
				r.Header.Set("PAYMENT-SIGNATURE", base64.StdEncoding.EncodeToString([]byte(`{"x402Version":2,"payload":{"authorization":{"from":"0x3333333333333333333333333333333333333333"}},"resource":{"url":"fake"},"extensions":{"bazaar":"fake"}}`)))
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			return w
		}
		w := call(false)
		raw, err := base64.StdEncoding.DecodeString(w.Header().Get("PAYMENT-REQUIRED"))
		if w.Code != 402 || err != nil || strings.Contains(string(raw), "private-value") {
			t.Fatal(w.Code, err, w.Body)
		}
		var challenge map[string]any
		if err := json.Unmarshal(raw, &challenge); err != nil {
			t.Fatal(err)
		}
		var meta struct {
			Extensions struct {
				Bazaar struct {
					Info struct {
						Input struct {
							ToolName string
							Example  map[string]any
						}
					}
				}
			}
		}
		if err := json.Unmarshal(raw, &meta); err != nil {
			t.Fatal(err)
		}
		input := meta.Extensions.Bazaar.Info.Input
		if input.ToolName != name || input.Example == nil || name == "weather_forecast" && input.Example["lat"] != 51.5074 || name == "weather_lookup" && input.Example["place"] != "London, UK" {
			t.Fatal(input)
		}
		// The client-facing attribution extension must never reach the facilitator.
		extensions := challenge["extensions"].(map[string]any)
		if w.Header().Get(payment.HeaderDiscoveryHint) == "" {
			t.Fatal("missing optional attribution header hint")
		}
		delete(extensions, "m3o-discovery")
		encoded, _ := json.Marshal([]any{challenge["resource"], extensions})
		expected = string(encoded)
		w = call(true)
		if len(calls) != 2 || !strings.HasSuffix(calls[0], "/verify") || !strings.HasSuffix(calls[1], "/settle") {
			t.Fatal(calls, w.Body)
		}
	}
}

func TestDiscoveryExamplesForDiscussionKnowledgeAndRail(t *testing.T) {
	for _, spec := range []service.Spec{chat.Spec, islam.Spec, transit.Spec} {
		if err := service.Register(spec); err != nil {
			t.Fatal(err)
		}
	}
	wants := map[string]struct {
		required string
		input    map[string]any
	}{
		"chat_messages":  {"room", map[string]any{"room": "news_456"}},
		"islam_read":     {"path", map[string]any{"path": "/quran/2/255"}},
		"transit_trains": {"station", map[string]any{"station": "KGX", "rows": 5}},
	}
	for _, derived := range tool.PreviewDerived() {
		want, ok := wants[derived.Name]
		if !ok {
			continue
		}
		if got := ExampleInput(derived); !reflect.DeepEqual(got, want.input) {
			t.Errorf("%s got example %#v, want %#v", derived.Name, got, want.input)
		}
		required, _ := api.ToolSchema(derived)["required"].([]string)
		if !slices.Contains(required, want.required) {
			t.Errorf("%s missing required argument %s", derived.Name, want.required)
		}
		delete(wants, derived.Name)
	}
	if len(wants) != 0 {
		t.Fatalf("missing derived tools: %v", wants)
	}
}
