package agent

import (
	"context"
	"testing"

	gmai "go-micro.dev/v6/model"
)

func TestNativeScopeEnforcedAtDispatch(t *testing.T) {
	for _, tc := range []struct {
		name    string
		allowed bool
	}{
		{"notes.Server.List", true}, {"notes_list", true},
		{"mail.Server.Search", false}, {"search_find", false},
		{"delegate", false}, {"micro_agents", false},
	} {
		ran := false
		handler := enforceNativeScope([]string{"notes"}, false)(func(_ context.Context, call gmai.ToolCall) gmai.ToolResult {
			ran = true
			return gmai.ToolResult{ID: call.ID}
		})
		got := handler(context.Background(), gmai.ToolCall{Name: tc.name})
		if ran != tc.allowed || (got.Refused != "") == tc.allowed {
			t.Fatalf("%s ran=%v refusal=%s", tc.name, ran, got.Refused)
		}
	}
	for _, name := range []string{"notes_list", "search_find", "delegate"} {
		handler := enforceNativeScope(nil, false)(func(_ context.Context, call gmai.ToolCall) gmai.ToolResult {
			t.Fatalf("empty grant dispatched %s", call.Name)
			return gmai.ToolResult{}
		})
		if got := handler(context.Background(), gmai.ToolCall{Name: name}); got.Refused == "" {
			t.Fatalf("empty grant accepted %s", name)
		}
	}
}
