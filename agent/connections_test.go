package agent

import (
	"encoding/json"
	"fmt"
	"io"
	"mu/internal/auth"
	"mu/internal/privacy"
	"mu/internal/thread"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

type connectionTransport func(*http.Request) (*http.Response, error)

func (f connectionTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestConnectionRoundTrip(t *testing.T) {
	const owner = "remote_test_account"
	if e := auth.Create(&auth.Account{ID: owner, Admin: true, Created: time.Now()}); e != nil {
		t.Fatal(e)
	}
	a, _, e := CreateAgent(owner, "Engineering", "hosted", "Review projects", "", nil, false)
	if e != nil {
		t.Fatal(e)
	}
	old := remoteHTTP
	defer func() { remoteHTTP = old }()
	var alias, other string
	calls, models := 0, 0
	remoteHTTP = &http.Client{Transport: connectionTransport(func(r *http.Request) (*http.Response, error) {
		raw, _ := io.ReadAll(r.Body)
		body := string(raw)
		res := &http.Response{StatusCode: 200, Header: make(http.Header)}
		var out string
		switch r.URL.Host {
		case "tools.example":
			if r.Header.Get("Authorization") != "Bearer server-secret" {
				t.Error("wrong MCP credential")
			}
			var request struct {
				Method string
				ID     int
				Params struct{ Name string }
			}
			if err := json.Unmarshal(raw, &request); err != nil {
				return nil, err
			}
			result := "{}"
			switch request.Method {
			case "initialize":
				result = `{"protocolVersion":"2025-06-18"}`
				res.Header.Set("Mcp-Session-Id", "abc")
			case "notifications/initialized":
				res.StatusCode = 202
			case "tools/list":
				result = `{"tools":[{"name":"projects","inputSchema":{"type":"object","properties":{}}},{"name":"other"}]}`
			case "tools/call":
				if request.Params.Name != "projects" || r.Header.Get("Mcp-Session-Id") != "abc" {
					t.Error("bad MCP dispatch")
				}
				calls++
				result = `{"content":[{"type":"text","text":"project-lime"}]}`
			default:
				t.Error(request.Method)
			}
			out = fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":%s}`, request.ID, result)
		case "model.example":
			if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer model-secret" || strings.Contains(body, "server-secret") {
				t.Error("wrong endpoint or credential")
			}
			if !strings.Contains(body, alias) || strings.Contains(body, other) {
				t.Error("incorrect grant")
			}
			models++
			if models == 1 {
				out = fmt.Sprintf(`{"choices":[{"message":{"tool_calls":[{"id":"call1","type":"function","function":{"name":"%s","arguments":"{}"}}]}}]}`, alias)
			} else {
				if !strings.Contains(body, "project-lime") {
					t.Error("missing tool response")
				}
				out = `{"choices":[{"message":{"content":"Lime"}}]}`
			}
		default:
			t.Error("unexpected endpoint")
		}
		res.Body = io.NopCloser(strings.NewReader(out))
		return res, nil
	})}
	post := func(values url.Values) {
		r := httptest.NewRequest("POST", "/account", strings.NewReader(values.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if err := changeConnection(r, owner); err != nil {
			t.Fatal(err)
		}
	}
	post(url.Values{"operation": {"mcp"}, "name": {"Tasks"}, "endpoint": {"https://tools.example/mcp"}, "token": {"server-secret"}})
	post(url.Values{"operation": {"model"}, "name": {"Provider"}, "endpoint": {"https://model.example/v1"}, "model": {"alpha"}, "token": {"model-secret"}})
	items := connections(owner).Items
	alias = items[0].alias(items[0].Tools[0])
	other = items[0].alias(items[0].Tools[1])
	if e := saveChoices(owner, a.ID, "", items[1].ID, []string{alias}, true); e != nil {
		t.Fatal(e)
	}
	post(url.Values{"operation": {"default"}, "id": {a.ID}})
	id, _, th := defaultConversation(owner)
	if id != a.ID || th.ID == thread.Root(owner).ID || thread.Get(owner, th.ID).Agent != a.ID {
		t.Fatal("wrong conversation")
	}
	if connections("another").get(items[0].ID) != nil || DefaultAgent("another") != "" {
		t.Fatal("account crossover")
	}
	if strings.Contains(ConnectionSettings(owner, "csrf")+ConnectionFields(owner, id), "-secret") {
		t.Fatal("credential in HTML")
	}
	opts, e := AskAs(owner, a.ID)
	if e != nil {
		t.Fatal(e)
	}
	run, ok := buildNativeAgent(owner, "Which project?", opts)
	if !ok || run.provider != "connected" {
		t.Fatal("wrong provider")
	}
	resp, e := run.agent.Ask(privacy.With(t.Context()), run.question)
	if e != nil || resp.Reply != "Lime" || calls != 1 {
		t.Fatalf("unexpected answer %v %v, %d calls", resp, e, calls)
	}
	// An explicitly empty service grant must survive construction. A nil
	// Services option would allow discovery of the whole registry.
	noTools := opts
	noTools.NoTools = true
	restricted, ok := buildNativeAgent(owner, "Summarise this", noTools)
	if !ok {
		t.Fatal("could not build a tool-free agent")
	}
	if services := restricted.agent.Options().Services; services == nil || len(services) != 0 {
		t.Fatalf("expected explicit empty discovery scope, got %#v", services)
	}
	post(url.Values{"operation": {"remove"}, "id": {items[1].ID}})
	if _, _, _, _, ok := nativeModelForAccount(owner, opts); ok {
		t.Fatal("silent provider fallback")
	}
}
func TestRejectUnsafeConnection(t *testing.T) {
	for _, endpoint := range []string{"http://localhost", "https://me:secret@host", "https://host?token=value", "https://127.0.0.1/", "https://[::1]/"} {
		r, e := (connection{URL: endpoint}).request(t.Context(), nil)
		if e == nil {
			_, e = remoteResponse(r)
		}
		if e == nil {
			t.Fatal(endpoint)
		}
	}
}
