package agent

import (
	"context"
	"slices"
	"strings"

	gmai "go-micro.dev/v6/model"
	"mu/internal/service"
)

// namedOperation recognises an explicit service and method in a personal
// chat. The caller has already intersected the model and account grants.
// Only reads can narrow a turn this way. Writes keep the usual agent flow.
func namedOperation(prompt string, allowed []string, opts QueryOpts) string {
	if !defaultMicroChat(opts) || opts.NoTools || opts.anonymousTools || opts.Context.Room != "" || len(opts.Context.Messages) > 0 || opts.Extra != "" {
		return ""
	}
	words := strings.Fields(prompt)
	if len(words) < 2 {
		return ""
	}
	name := strings.ToLower(words[0])
	if !slices.Contains(allowed, name) {
		return ""
	}
	spec, ok := service.SpecFor(name)
	if !ok || spec.Handler == nil {
		return ""
	}
	for method, ep := range spec.Endpoints {
		if strings.EqualFold(words[1], method) && !ep.Writes && !ep.Destructive && ep.Needs != service.Operator {
			return spec.Tool(method)
		}
	}
	return ""
}

func onlyOperation(tool string) gmai.ToolWrapper {
	return func(next gmai.ToolHandler) gmai.ToolHandler {
		return func(ctx context.Context, call gmai.ToolCall) gmai.ToolResult {
			if NativeToolName(call.Name) != tool {
				return gmai.ToolResult{ID: call.ID, Refused: "not_permitted", Content: `{"error":"Use only the requested service operation."}`}
			}
			return next(ctx, call)
		}
	}
}
