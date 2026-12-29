package api

import (
	"encoding/json"
	"io"
	"mu/internal/auth"
	"mu/internal/service"
	"net/http"
	"slices"
	"strings"
)

// InputSchema is shared by Micro and external MCP clients. Both dispatch
// through Operation.invoke after checking the authority of their caller.
func (op Operation) InputSchema() map[string]any { return ToolSchema(Tool{Params: op.Params}) }

// Workspace operations are explicitly reviewed for direct assistant and MCP use.
// Keep service tools and actions that start another agent out of this path.
func WorkspaceOperation(name string) bool {
	op := operation(name)
	return op != nil && op.Workspace
}

func workspaceFor(r *http.Request) []Operation {
	if r == nil {
		return nil
	}
	token := auth.TokenFromRequest(CredentialRequest(r))
	if token == nil {
		return nil
	}
	out := []Operation{}
	for _, op := range Operations {
		if op.Workspace && permitted(token, &op) {
			out = append(out, op)
		}
	}
	return out
}

// WorkspaceHandler exposes discovery and calls to authenticated API clients.
func WorkspaceHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	r = CredentialRequest(r)
	if auth.TokenFromRequest(r) == nil {
		writeFailure(w, r, Fail(401, "unauthenticated", "An API token is required"))
		return
	}
	if r.Method == http.MethodGet {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"operations": workspaceFor(r)})
		return
	}
	if r.Method != http.MethodPost {
		w.WriteHeader(405)
		return
	}
	var req struct {
		Name string         `json:"name"`
		Args map[string]any `json:"arguments"`
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBytes))
	d.DisallowUnknownFields()
	if d.Decode(&req) != nil || d.Decode(new(any)) != io.EOF || !WorkspaceOperation(req.Name) {
		writeFailure(w, r, Fail(400, "invalid_arguments", "Provide a workspace operation name and arguments"))
		return
	}
	RespondOperation(w, r, req.Name, req.Args)
}

// CallPersonal runs only from authenticated, unrestricted personal Micro chat.
func CallPersonal(owner, name string, args map[string]any) (string, error) {
	op := operation(name)
	if owner == "" || strings.HasPrefix(owner, "group:") || op == nil || !op.Workspace {
		return "", Fail(403, "forbidden", "Workspace operation unavailable")
	}
	result, err := op.invoke(owner, args)
	if err != nil {
		return "", err
	}
	b, err := json.Marshal(result)
	if len(b) > maxResultBytes {
		return "", Fail(413, "too_large", "Request fewer items")
	}
	return string(b), err
}

func ServiceOperations() []Operation {
	return []Operation{
		{Workspace: true, Name: "services_list", Description: "Find services on the Services page and see which are pinned. This does not grant permission to call them.", Params: []ToolParam{{Name: "query", Type: "string", Description: "Filter by name, label or description"}}, Handle: func(owner string, raw json.RawMessage) (any, error) {
			var req struct{ Query string }
			if err := Decode(raw, &req); err != nil {
				return nil, err
			}
			acc, err := auth.GetAccount(owner)
			if err != nil {
				return nil, err
			}
			q := strings.ToLower(strings.TrimSpace(req.Query))
			out := []map[string]any{}
			for _, s := range service.Nav() {
				if strings.Contains(strings.ToLower(s.Name+" "+s.NavLabel()+" "+s.Description), q) {
					out = append(out, map[string]any{"name": s.Name, "label": s.NavLabel(), "pinned": slices.Contains(acc.PinnedServices(), s.Name), "page": s.Page})
				}
			}
			return out, nil
		}},
		{Workspace: true, Name: "services_pin", Description: "Pin or unpin a service on Home only on an explicit user request.", Writes: true, Params: []ToolParam{{Name: "name", Type: "string", Required: true, Description: "Service name"}, {Name: "pinned", Type: "boolean", Required: true, Description: "True to pin, false to remove"}}, Handle: func(owner string, raw json.RawMessage) (any, error) {
			var req struct {
				Name   string
				Pinned bool
			}
			if err := Decode(raw, &req); err != nil {
				return nil, err
			}
			acc, err := auth.GetAccount(owner)
			if err != nil {
				return nil, err
			}
			name := strings.ToLower(strings.TrimSpace(req.Name))
			if err := setServicePin(acc, name, req.Pinned); err != nil {
				return nil, err
			}
			return map[string]any{"name": name, "pinned": slices.Contains(acc.PinnedServices(), name)}, nil
		}},
	}
}
