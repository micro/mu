package service

import (
	"context"
	"log/slog"
	"os"
	"strings"

	microerrors "go-micro.dev/v6/errors"
)

// Apply the same default to direct clients and model calls. A missing
// agent marker must never turn an untrusted call into an interactive one.
func executionPolicy(ctx context.Context, name, method string) error {
	if name != "shell" && !(name == "code" && strings.EqualFold(method, "Git")) {
		return nil
	}
	account := AccountFrom(ctx)
	rpc := RPC(name, method)
	allowed := false
	for _, entry := range strings.Split(os.Getenv("SHELL_RPC_GRANTS"), ",") {
		id, action, ok := strings.Cut(strings.TrimSpace(entry), ":")
		if ok && id != "" && id == account && action == rpc {
			allowed = true
			break
		}
	}
	// Never log commands, file contents or credentials.
	slog.Info("workspace execution request", "rpc", rpc, "account", account, "agent", InAgentRun(ctx), "allowed", allowed)
	if !allowed {
		return microerrors.Forbidden(name, "Workspace execution requires an explicit grant for %s", rpc)
	}
	return nil
}
