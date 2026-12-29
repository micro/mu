package server

import (
	"encoding/json"
	"mu/internal/api"
	"mu/internal/auth"
	"mu/internal/thread"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestWorkspaceAccess(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	old := api.Operations
	api.Operations = workspaceOperations()
	defer func() { api.Operations = old }()
	seen := map[string]bool{}
	for _, op := range api.Operations {
		if !op.Workspace {
			continue
		}
		if seen[op.Name] || api.HasTool(op.Name) || op.Handle == nil {
			t.Fatalf("invalid workspace operation %s", op.Name)
		}
		seen[op.Name] = true
	}
	for _, name := range []string{"home_brief", "work_brief", "home_overview", "home_library", "account_profile", "inbox_unread", "inbox_mark_read", "agent_list", "work_list", "work_schedules", "studio_apps", "studio_builds", "services_list", "services_pin", "home_activity", "home_apps", "home_feed"} {
		if !seen[name] {
			t.Fatal(name)
		}
	}
	const owner = "workspace_access_test"
	if err := auth.Create(&auth.Account{ID: owner, Name: "Fixture", Created: time.Now()}); err != nil {
		t.Fatal(err)
	}
	token := func(scope string) string {
		_, raw, err := auth.CreateToken(owner, scope, []string{"read", scope}, time.Time{})
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	read := token("api:inbox")
	limited := token(auth.ScopePrefix + "mail")
	th := thread.Open(owner, thread.WebClient, "example")
	thread.Add(thread.Message{Account: owner, Thread: th.ID, Role: thread.RoleAgent, Text: "fixture"})
	call := func(path, method, credential, body string) string {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if credential != "" {
			r.Header.Set("Authorization", "Bearer "+credential)
		}
		r.Header.Set("Content-Type", "application/json")
		if !scopedRequestAllowed(r) {
			t.Fatal("outer scope gate rejected", path)
		}
		w := httptest.NewRecorder()
		if path == "/mcp" {
			publicMCPHandler(w, r)
		} else {
			api.WorkspaceHandler(w, r)
		}
		return w.Body.String()
	}
	for _, name := range []string{"home_brief", "work_brief", "home_overview", "home_activity", "agent_list", "inbox_unread", "home_library", "work_list", "work_schedules", "studio_apps", "studio_builds", "account_profile", "services_list", "home_feed", "home_apps"} {
		if got, err := api.CallPersonal(owner, name, nil); err != nil || !json.Valid([]byte(got)) {
			t.Errorf("%s: %v", name, err)
		}
	}
	const list = `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	const query = `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"inbox_unread","arguments":{}}}`
	for _, raw := range []string{read, limited, ""} {
		for _, body := range []string{call("/workspace", "GET", raw, ""), call("/mcp", "POST", raw, list)} {
			if strings.Contains(body, "inbox_unread") != (raw == read) || strings.Contains(body, "work_list") || strings.Contains(body, `"name":"inbox_mark_read"`) {
				t.Fatalf("wrong discovery %.400s", body)
			}
		}
		if got := call("/mcp", "POST", raw, query); strings.Contains(got, th.ID) != (raw == read) {
			t.Fatalf("wrong MCP result %.400s", got)
		}
	}
	got := call("/workspace", "POST", read, `{"name":"inbox_unread","arguments":{}}`)
	personal, err := api.CallPersonal(owner, "inbox_unread", nil)
	if err != nil || !json.Valid([]byte(got)) || !strings.Contains(got, th.ID) || !strings.Contains(personal, th.ID) {
		t.Fatalf("mismatched results %v %s %s", err, got, personal)
	}
	call("/workspace", "POST", read, `{"name":"inbox_mark_read","arguments":{"all":true}}`)
	if !thread.Unread(*thread.Get(owner, th.ID)) {
		t.Fatal("read-only token changed inbox")
	}
	_, write, err := auth.CreateToken(owner, "workspace writer", []string{"read", "write", "api:inbox"}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	marked := call("/mcp", "POST", write, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"inbox_mark_read","arguments":{"id":"`+th.ID+`"}}}`)
	if thread.Unread(*thread.Get(owner, th.ID)) {
		t.Fatal("MCP failed to mark selected conversation", marked)
	}
	if _, err := api.CallPersonal(owner, "inbox_mark_unread", map[string]any{"id": th.ID}); err != nil || !thread.Unread(*thread.Get(owner, th.ID)) {
		t.Fatal("personal mark unread", err)
	}
	if _, err := api.CallPersonal(owner, "inbox_list", map[string]any{"account_id": "someone_else"}); err == nil {
		t.Fatal("accepted injected owner")
	}
	for _, name := range []string{"agent_ask", "work_retry", "work_submit"} {
		if _, err := api.CallPersonal(owner, name, nil); err == nil || seen[name] {
			t.Fatal(name)
		}
	}
}
