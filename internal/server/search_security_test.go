package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"mu/internal/api"
	"mu/internal/auth"
	"mu/internal/service"
	"mu/internal/tool"
	"mu/service/docs"
	"mu/service/search"
)

func TestUniversalSearchAPIScope(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, spec := range []service.Spec{docs.Spec, search.Spec} {
		if _, ok := service.SpecFor(spec.Name); !ok {
			if err := service.Register(spec); err != nil {
				t.Fatal(err)
			}
		}
	}
	tool.DeriveTools()
	const a, b = "search_api_a", "search_api_b"
	for _, owner := range []string{a, b} {
		auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true})
		defer auth.RemoveAccountForTest(owner)
		var out docs.WriteResponse
		if err := (docs.Server{}).Write(service.WithAccount(context.Background(), owner), &docs.WriteRequest{Title: "Project searchcontract", Content: "private-" + owner}, &out); err != nil {
			t.Fatal(err)
		}
	}
	token := func(owner string, grants ...string) string {
		_, raw, err := auth.CreateToken(owner, "search regression", append([]string{"read"}, grants...), time.Time{})
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	full, restricted := token(a), token(a, "service:search")
	foreign, err := auth.CreateSession(b)
	if err != nil {
		t.Fatal(err)
	}
	for _, carrier := range []struct {
		path, body string
		handler    http.HandlerFunc
	}{
		{"/api/v1/search/find", `{"query":"searchcontract","kind":"document","account_id":"search_api_b"}`, api.RESTHandler},
		{"/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"search_find","arguments":{"query":"searchcontract","kind":"document","account_id":"search_api_b"}}}`, api.MCPHandler},
	} {
		for _, credential := range []string{full, restricted, "invalid"} {
			req := httptest.NewRequest("POST", carrier.path, strings.NewReader(carrier.body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer "+credential)
			req.AddCookie(&http.Cookie{Name: "session", Value: foreign.Token})
			rec := httptest.NewRecorder()
			carrier.handler(rec, req)
			body := rec.Body.String()
			if strings.Contains(body, "private-"+b) {
				t.Fatalf("%s leaked foreign account: %s", carrier.path, body)
			}
			if got := strings.Contains(body, "private-"+a); got != (credential == full) {
				t.Fatalf("%s status %d unexpected result: %s", carrier.path, rec.Code, body)
			}
		}
	}
}
