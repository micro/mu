package gateway

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"mu/internal/api"
	"mu/internal/service"
	"mu/internal/tool"
	"mu/service/apps"
)

func TestAnonymousSDKDiscovery(t *testing.T) {
	if _, ok := service.SpecFor("apps"); !ok {
		if err := service.Register(apps.Spec); err != nil {
			t.Fatal(err)
		}
	}
	tool.DeriveTools()
	call := func(method, params string) string {
		r := httptest.NewRequest("POST", "https://micro.test/mcp?tools=apps", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"`+method+`","params":`+params+`}`))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		Handler(http.HandlerFunc(api.MCPHandler)).ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	tools := call("tools/list", "{}")
	if !strings.Contains(tools, "apps_sdk") || !strings.Contains(tools, "apps_preview") || strings.Contains(tools, "wallet_send") {
		t.Fatal("incorrect catalogue")
	}
	for args, word := range map[string]string{`{}`: "mu.store", `{"service":"apps"}`: "Showcase", `{"service":"apps","method":"showcase"}`: "interface Client", `{"service":"apps","method":"Delete"}`: "unavailable"} {
		got := call("tools/call", `{"name":"apps_sdk","arguments":`+args+`}`)
		if !strings.Contains(got, word) || strings.Contains(got, "apps_delete") {
			t.Fatalf("%s => %s", args, got)
		}
	}
}
