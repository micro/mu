package agent

import (
	"encoding/json"
	"mu/internal/api"
	"mu/internal/thread"
	"strings"
)

// Resolve chooses only a built-in agent or one owned by this account.
func Resolve(account, slug string) (string, error) {
	if slug == "" {
		return DefaultPlatformAgent, nil
	}
	id, ok := agentSlugTarget(account, slug)
	if !ok {
		return "", api.Fail(404, "not_found", "No agent with that name")
	}
	return id, nil
}

func PublicOperations() []api.Operation {
	return append(briefOperations(), []api.Operation{
		{Name: "agent_create", Description: "Create an owned agent with instructions and an explicit service scope. Does not issue a token. Do not blindly retry creation.", Writes: true, Params: []api.ToolParam{
			{Name: "name", Type: "string", Description: "Agent name, up to 60 bytes.", Required: true},
			{Name: "prompt", Type: "string", Description: "Reusable instructions, up to 8000 bytes.", Required: true},
			{Name: "services", Type: "array", Description: "Nonempty list of permitted service names, such as web and news.", Required: true},
		}, Handle: func(account string, raw json.RawMessage) (any, error) {
			var in map[string]any
			if err := api.Decode(raw, &in); err != nil {
				return nil, err
			}
			result, err := createFocusedAgent(account, in)
			if err != nil {
				return nil, api.Fail(400, "invalid_arguments", err.Error())
			}
			return json.RawMessage(result), nil
		}},
		{Workspace: true, Name: "agent_list", Description: "List the agents you can ask.", Handle: func(account string, raw json.RawMessage) (any, error) {
			out := []map[string]any{{"name": SlugFor(account, DefaultPlatformAgent), "description": "The default agent"}}
			for _, a := range Agents(account) {
				if !a.Ready() {
					continue
				}
				out = append(out, map[string]any{"id": a.ID, "name": Slug(a), "description": a.Description, "services": a.Services})
			}
			return map[string]any{"agents": out}, nil
		}},
		{Name: "agent_ask", Description: "Ask an agent. Pass the returned thread ID to continue the saved conversation.", Writes: true, Params: []api.ToolParam{
			{Name: "prompt", Type: "string", Description: "Your instruction, up to 8000 bytes.", Required: true},
			{Name: "agent", Type: "string", Description: "Agent name; defaults to Micro."},
			{Name: "thread", Type: "string", Description: "An owned conversation ID to continue."},
		}, Handle: func(account string, raw json.RawMessage) (any, error) {
			var req struct {
				Prompt string `json:"prompt"`
				Agent  string `json:"agent"`
				Thread string `json:"thread"`
			}
			if err := api.Decode(raw, &req); err != nil {
				return nil, err
			}
			if strings.TrimSpace(req.Prompt) == "" || len(req.Prompt) > askLimit {
				return nil, api.Fail(400, "invalid_arguments", "Prompt must contain 1–8000 bytes")
			}
			// An omitted agent continues the conversation with its existing agent.
			id := DefaultAgent(account)
			if req.Thread != "" {
				t := thread.Get(account, req.Thread)
				if t == nil {
					return nil, api.Fail(404, "not_found", "No conversation with that ID")
				}
				id = t.Agent
			}
			if req.Agent != "" || id == "" {
				var err error
				id, err = Resolve(account, req.Agent)
				if err != nil {
					return nil, err
				}
			}
			if reason, ok := affordable(account); !ok {
				return nil, api.Fail(402, "insufficient_credits", reason)
			}
			res, err := Ask(AskRequest{Account: account, Client: thread.WebClient, On: req.Thread, Text: req.Prompt, Agent: id, Trigger: "api"})
			if err != nil {
				return nil, err
			}
			thread.MarkSeen(account, res.Thread)
			return apiAnswer{Text: res.Text, Thread: res.Thread, Agent: SlugFor(account, id)}, nil
		}},
	}...)
}
