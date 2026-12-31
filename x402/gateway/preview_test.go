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

func TestGuestAppPreview(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GUEST_MAX_PER_IP", "2")
	t.Setenv("MU_DOMAIN", "micro.test")
	if _, ok := service.SpecFor("apps"); !ok {
		if err := service.Register(apps.Spec); err != nil {
			t.Fatal(err)
		}
	}
	tool.DeriveTools()
	list := httptest.NewRecorder()
	api.MCPHandler(list, httptest.NewRequest("POST", "https://micro.test/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)))
	if !strings.Contains(list.Body.String(), "apps_preview") || api.ToolNeedsAuth("apps_preview") {
		t.Fatal("incorrect authentication requirement")
	}
	for i, path := range []string{"/mcp", "/api/v1/apps/preview", "/mcp"} {
		args := `{"name":"Calculator","html":"<h1>Calculator</h1>"}`
		h := api.RESTHandler
		if path == "/mcp" {
			h = api.MCPHandler
			args = `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"apps_preview","arguments":` + args + `}}`
		}
		r := httptest.NewRequest("POST", "https://micro.test"+path, strings.NewReader(args))
		r.Header.Set("Content-Type", "application/json")
		r.RemoteAddr = "192.0.2.119:1245"
		w := httptest.NewRecorder()
		Handler(http.HandlerFunc(h)).ServeHTTP(w, r)
		if i == 2 {
			if w.Code != 429 {
				t.Fatalf("missing limit: %d", w.Code)
			}
			continue
		}
		if w.Code != 200 || !strings.Contains(w.Body.String(), "/apps/preview/") || !strings.Contains(w.Body.String(), "expires_at") {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
	}
}
