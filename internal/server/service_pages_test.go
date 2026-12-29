package server

import (
	"encoding/json"
	"mu/internal/api"
	"mu/internal/service"
	"mu/internal/tool"
	"mu/service/dns"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestServicePageMountsAreExact(t *testing.T) {
	mux := http.NewServeMux()
	registerServicePages(mux, []service.Spec{{Name: "dns", Page: "/dns"}, {Name: "news"}})
	for _, path := range []string{"/dns", "/news", "/dns/other", "/unknown", "/admin"} {
		_, pattern := mux.Handler(httptest.NewRequest("GET", path, nil))
		if (pattern != "") != (path == "/dns") {
			t.Fatalf("%s matched %q", path, pattern)
		}
	}
}

func TestServiceDiscoveryByName(t *testing.T) {
	dns.Load()
	tool.DeriveTools()
	for _, tc := range []struct {
		path   string
		status int
	}{
		{"/api/v1/dns", 200}, {"/api/v1/missing-service", 404}, {"/api/v1/dns/lookup/other", 404},
	} {
		w := httptest.NewRecorder()
		publicRESTHandler(w, httptest.NewRequest("GET", tc.path, nil))
		if w.Code != tc.status {
			t.Fatal(tc, w.Code, w.Body.String())
		}
		if tc.status == 200 {
			var got struct {
				Service, Page string
				Methods       []struct {
					Path, Tool string
					Schema     map[string]any `json:"input_schema"`
				}
			}
			if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || got.Service != "dns" || got.Page != "/dns" || len(got.Methods) != 1 || got.Methods[0].Tool != "dns_lookup" || got.Methods[0].Schema == nil || api.RESTToolName(got.Methods[0].Path) != got.Methods[0].Tool || got.Methods[0].Path != "/api/v1/dns/lookup" {
				t.Fatal(w.Body.String(), err)
			}
		}
	}
}
