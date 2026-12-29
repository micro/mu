package agent

import (
	"context"
	"testing"

	gmai "go-micro.dev/v6/model"
	"mu/internal/service"
)

func TestNativeScopeEnforcedAtDispatch(t *testing.T) {
	for _, tc := range []struct {
		name    string
		allowed bool
	}{
		{"notes.Server.List", true}, {"notes_list", true},
		{"mail.Server.Search", false}, {"search_find", false},
		{"delegate", false}, {"micro_agents", false}, {"inbox_unread", false}, {"inbox_mark_read", false}, {"work_list", false},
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

func TestPublicToolPrincipalCleared(t *testing.T) {
	for _, opts := range []QueryOpts{{Public: true, walletAgent: "owner-agent"}, {anonymousTools: true, walletAgent: "owner-agent"}} {
		account, wallet := nativeToolPrincipal("owner", opts)
		h := injectPrincipal(account, wallet, true)(func(ctx context.Context, call gmai.ToolCall) gmai.ToolResult {
			if service.AccountFrom(ctx) != "" || service.WalletAgent(ctx) != "" || !service.RestrictedCaller(ctx) {
				t.Fatal("public tool inherited a private principal")
			}
			return gmai.ToolResult{}
		})
		h(service.WithWalletAgent(service.WithAccount(context.Background(), "other"), "other-agent"), gmai.ToolCall{})
	}
}
