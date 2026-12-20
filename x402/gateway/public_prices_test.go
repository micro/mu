package gateway

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"mu/internal/api"
	"mu/internal/quota"
	"mu/internal/service"
	"mu/internal/tool"
	"mu/service/blog"
	"mu/service/places"
	"mu/service/routes"
	textsvc "mu/service/text"
)

func TestPublicPricesByCanonicalTool(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("MU_DOMAIN", "micro.test")
	t.Setenv("X402_HOST", "m3o.test")
	t.Setenv("X402_PAY_TO", "0x2222222222222222222222222222222222222222")
	t.Setenv("X402_VERSION", "2")
	old := quota.Enabled
	defer func() { quota.Enabled = old }()
	quota.Enabled = func() bool { return true }
	if err := quota.LoadFromTree(); err != nil {
		t.Fatal(err)
	}
	for _, spec := range []service.Spec{routes.Spec, places.Spec, textsvc.Spec} {
		if _, ok := service.SpecFor(spec.Name); !ok {
			if err := service.Register(spec); err != nil {
				t.Fatal(err)
			}
		}
	}
	tool.DeriveTools()
	h := Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Fatal("unpaid request reached dispatch") }))
	for _, tc := range []struct{ name, amount, credits string }{
		{"text_classify", "20000", "10000"},
		{"text_extract", "100000", "60000"},
		{"places_search", "100000", "60000"},
		{"places_nearby", "100000", "50000"},
		{"routes_eta", "40000", "30000"},
		{"routes_directions", "50000", "40000"},
		{"routes_nearest", "150000", "30000"},
		{"text_summarize", "30000", "30000"},
	} {
		for _, host := range []string{"m3o.test", "micro.test"} {
			for _, mcp := range []bool{true, false} {
				if !mcp && tc.name == "text_summarize" {
					continue
				}
				path := api.RESTPrefix + strings.Replace(tc.name, "_", "/", 1)
				body := "{}"
				if mcp {
					path = "/mcp"
					body = `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"` + tc.name + `","arguments":{}}}`
				}
				r := httptest.NewRequest("POST", "https://"+host+path, strings.NewReader(body))
				w := httptest.NewRecorder()
				h.ServeHTTP(w, r)
				data, err := base64.StdEncoding.DecodeString(w.Header().Get("PAYMENT-REQUIRED"))
				var envelope struct{ Accepts []struct{ Amount string } }
				if w.Code != 402 || err != nil || json.Unmarshal(data, &envelope) != nil || len(envelope.Accepts) == 0 {
					t.Fatalf("%s %s: %d %s", host, path, w.Code, w.Body)
				}
				want := tc.amount
				if host == "micro.test" {
					want = tc.credits
				}
				if got := envelope.Accepts[0].Amount; got != want {
					t.Fatalf("%s %s: amount %s, want %s", host, tc.name, got, want)
				}
			}
		}
	}
}

func TestPublicBlogDiscoveryIsFreeOnBothDoors(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("MU_DOMAIN", "micro.test")
	t.Setenv("X402_HOST", "m3o.test")
	t.Setenv("X402_PAY_TO", "0x2222222222222222222222222222222222222222")
	old := quota.Enabled
	t.Cleanup(func() { quota.Enabled = old })
	quota.Enabled = func() bool { return true }
	if _, ok := service.SpecFor(blog.Spec.Name); !ok {
		if err := service.Register(blog.Spec); err != nil {
			t.Fatal(err)
		}
	}
	tool.DeriveTools()
	h := Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/mcp" {
			api.MCPHandler(w, r)
			return
		}
		api.RESTHandler(w, r)
	}))
	for _, host := range []string{"micro.test", "m3o.test"} {
		for _, call := range []struct{ path, body string }{{"/api/v1/blog/search", `{"query":"protocols"}`}, {"/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"blog_search","arguments":{"query":"protocols"}}}`}} {
			w := httptest.NewRecorder()
			r := httptest.NewRequest("POST", "https://"+host+call.path, strings.NewReader(call.body))
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Accept", "application/json, text/event-stream")
			h.ServeHTTP(w, r)
			if w.Code != http.StatusOK || w.Header().Get("PAYMENT-REQUIRED") != "" || !strings.Contains(w.Body.String(), "posts") || strings.Contains(w.Body.String(), `"isError":true`) {
				t.Fatalf("free discovery gated: %s %s %d %s", host, call.path, w.Code, w.Body)
			}
		}
	}
	if t1, ok := api.ToolByName("blog_search"); !ok || api.PublicX402Tool(t1) || api.ToolNeedsAuth(t1.Name) {
		t.Fatal("public discovery incorrectly classified")
	}
	if t1, ok := api.ToolByName("blog_read"); !ok || !api.PublicX402Tool(t1) {
		t.Fatal("changed existing paid read eligibility")
	}
}
