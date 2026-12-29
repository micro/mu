package service

import (
	"context"
	"testing"
)

func TestWorkspaceExecutionGrants(t *testing.T) {
	t.Setenv("SHELL_RPC_GRANTS", "alice:Shell.Write,bob:Shell.Run")
	ctx := WithAccount(context.Background(), "alice")
	for _, caller := range []context.Context{ctx, WithAgentRun(ctx)} {
		for _, tc := range []struct {
			name, method string
			want         bool
		}{
			{"shell", "Run", false}, {"shell", "Write", true}, {"code", "Git", false}, {"code", "Read", true}, {"shell", "Future", false},
		} {
			if got := executionPolicy(caller, tc.name, tc.method) == nil; got != tc.want {
				t.Fatal(tc)
			}
		}
	}
	t.Setenv("SHELL_RPC_GRANTS", "")
	if executionPolicy(ctx, "shell", "Write") == nil {
		t.Fatal("revoked grant still active")
	}
}
