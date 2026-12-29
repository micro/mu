package agent

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	gm "go-micro.dev/v6/agent"
	ai "go-micro.dev/v6/model"
	"mu/internal/privacy"
	"mu/internal/safefetch"
)

// Remote connections never inherit the process proxy, redirects or site keys.
var remoteHTTP = &http.Client{Timeout: 90 * time.Second, Transport: &http.Transport{DialContext: safefetch.DialPublic, TLSHandshakeTimeout: 10 * time.Second, IdleConnTimeout: 30 * time.Second}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
var errRemote = errors.New("external connection failed; check the endpoint and credentials in Account")

type connection struct {
	ID, Name, URL, Token, Model string
	Tools                       []remoteTool
}
type remoteTool struct {
	Name, Description string
	InputSchema       struct{ Properties map[string]any }
}

func (c connection) request(ctx context.Context, payload any) (*http.Request, error) {
	u, e := url.Parse(c.URL)
	if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || u.RawQuery != "" || u.Port() != "" && u.Port() != "443" {
		return nil, errors.New("use a public HTTPS endpoint without credentials or query parameters")
	}
	b, e := json.Marshal(payload)
	if e != nil || len(b) > 2<<20 {
		return nil, errRemote
	}
	r, e := http.NewRequestWithContext(ctx, "POST", u.String(), bytes.NewReader(b))
	if e != nil {
		return nil, errRemote
	}
	r.Header.Set("Content-Type", "application/json")
	if c.Token != "" {
		r.Header.Set("Authorization", "Bearer "+c.Token)
	}
	return r, nil
}
func remoteResponse(r *http.Request) (*http.Response, error) {
	res, e := remoteHTTP.Do(r)
	if e != nil {
		return nil, errRemote
	}
	if res.StatusCode/100 != 2 {
		res.Body.Close()
		return nil, fmt.Errorf("external endpoint returned HTTP %d", res.StatusCode)
	}
	return res, nil
}

type rpcSession struct {
	connection
	session, version string
}

func (s *rpcSession) rpc(ctx context.Context, id int, method string, params any, out any) error {
	body := map[string]any{"jsonrpc": "2.0", "method": method, "params": params}
	if id != 0 {
		body["id"] = id
	}
	req, e := s.request(ctx, body)
	if e != nil {
		return e
	}
	req.Header.Set("Accept", "application/json, text/event-stream")
	if s.session != "" {
		req.Header.Set("Mcp-Session-Id", s.session)
	}
	if s.version != "" {
		req.Header.Set("MCP-Protocol-Version", s.version)
	}
	res, e := remoteResponse(req)
	if e != nil {
		return e
	}
	defer res.Body.Close()
	if id == 0 {
		return nil
	}
	if id == 1 {
		s.session = res.Header.Get("Mcp-Session-Id")
	}
	reader := io.LimitReader(res.Body, 1<<20)
	var envelope struct {
		ID     int
		Result json.RawMessage
	}
	if strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") {
		scan := bufio.NewScanner(reader)
		scan.Buffer(nil, 1<<20)
		for scan.Scan() {
			line := scan.Text()
			if !strings.HasPrefix(line, "data:") {
				continue
			}
			envelope.ID = 0
			envelope.Result = nil
			if json.Unmarshal([]byte(line[5:]), &envelope) == nil && envelope.ID == id {
				break
			}
		}
	} else if json.NewDecoder(reader).Decode(&envelope) != nil {
		return errRemote
	}
	if envelope.ID != id || len(envelope.Result) == 0 || json.Unmarshal(envelope.Result, out) != nil {
		return errRemote
	}
	return nil
}
func (c connection) session(ctx context.Context) (*rpcSession, error) {
	s := &rpcSession{connection: c}
	var hello struct{ ProtocolVersion string }
	if e := s.rpc(ctx, 1, "initialize", map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{}, "clientInfo": map[string]string{"name": "Micro", "version": "1"}}, &hello); e != nil {
		return nil, e
	}
	switch hello.ProtocolVersion {
	case "2025-06-18", "2025-03-26", "2025-11-25":
		s.version = hello.ProtocolVersion
	default:
		return nil, errors.New("unsupported MCP version")
	}
	return s, s.rpc(ctx, 0, "notifications/initialized", map[string]any{}, nil)
}
func (c *connection) discover(ctx context.Context) error {
	s, e := c.session(ctx)
	if e != nil {
		return e
	}
	args := map[string]string{}
	for i := 0; i < 10; i++ {
		var page struct {
			Tools      []remoteTool
			NextCursor string
		}
		if e = s.rpc(ctx, 2+i, "tools/list", args, &page); e != nil {
			return e
		}
		for _, t := range page.Tools {
			if len(t.Name) == 0 || len(t.Name) > 128 || len(t.Description) > 8192 {
				return errRemote
			}
			c.Tools = append(c.Tools, t)
		}
		if len(c.Tools) > 256 {
			return errors.New("too many tools")
		}
		if page.NextCursor == "" && len(c.Tools) > 0 {
			return nil
		}
		if page.NextCursor == "" {
			break
		}
		args["cursor"] = page.NextCursor
	}
	return errors.New("could not get a complete tool list")
}
func (c connection) alias(t remoteTool) string {
	return fmt.Sprintf("remote_%s_%x", c.ID, sha256.Sum256([]byte(t.Name)))[:40]
}
func (c connection) option(owner, id string, t remoteTool) gm.Option {
	alias := c.alias(t)
	return gm.WithTool(alias, t.Name+" — "+t.Description, t.InputSchema.Properties, func(ctx context.Context, args map[string]any) (string, error) {
		a := For(owner, id)
		if !a.Ready() || !a.grants(alias) || connections(owner).get(c.ID) == nil {
			return "", errors.New("tool disconnected")
		}
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		s, e := c.session(ctx)
		if e != nil {
			return "", e
		}
		var result json.RawMessage
		if args == nil {
			args = map[string]any{}
		}
		if e = s.rpc(ctx, 2, "tools/call", map[string]any{"name": t.Name, "arguments": args}, &result); e != nil {
			return "", e
		}
		if len(result) > 65536 {
			return "", errors.New("tool result too large")
		}
		return string(result), nil
	})
}

// The standard OpenAI transport follows redirects. Account-provided endpoints
// use a separate provider with the guarded transport and the same privacy layer.
func init() {
	ai.Register("connected", func(o ...ai.Option) ai.Model {
		return privacy.New(func(opts ...ai.Option) ai.Model { return &connectedModel{ai.NewOptions(opts...)} }, o...)
	})
}

type connectedModel struct{ opts ai.Options }

func (p *connectedModel) Init(opts ...ai.Option) error {
	for _, o := range opts {
		o(&p.opts)
	}
	return nil
}
func (p *connectedModel) Options() ai.Options { return p.opts }
func (p *connectedModel) String() string      { return "connected" }
func (p *connectedModel) Stream(context.Context, *ai.Request, ...ai.GenerateOption) (ai.Stream, error) {
	return nil, ai.ErrStreamingUnsupported
}
func (p *connectedModel) Generate(ctx context.Context, r *ai.Request, _ ...ai.GenerateOption) (*ai.Response, error) {
	type obj = map[string]any
	msgs := []obj{{"role": "system", "content": r.SystemPrompt}}
	for _, m := range r.Messages {
		msgs = append(msgs, obj{"role": m.Role, "content": m.Content})
	}
	if r.Prompt != "" {
		msgs = append(msgs, obj{"role": "user", "content": r.Prompt})
	}
	body := obj{"model": p.opts.Model}
	if p.opts.MaxTokens > 0 {
		body["max_tokens"] = p.opts.MaxTokens
	}
	var tools []obj
	allowed := map[string]bool{}
	for _, t := range r.Tools {
		allowed[t.Name] = true
		props := t.Properties
		if props == nil {
			props = map[string]any{}
		}
		tools = append(tools, obj{"type": "function", "function": obj{"name": t.Name, "description": t.Description, "parameters": obj{"type": "object", "properties": props}}})
	}
	if len(tools) > 0 {
		body["tools"] = tools
	}
	c := connection{URL: strings.TrimSuffix(p.opts.BaseURL, "/") + "/chat/completions", Token: p.opts.APIKey}
	var answer ai.Response
	for round := 0; round < 10; round++ {
		body["messages"] = msgs
		req, e := c.request(ctx, body)
		if e != nil {
			return nil, e
		}
		res, e := remoteResponse(req)
		if e != nil {
			return nil, e
		}
		var reply struct {
			Choices []struct {
				Finish  string `json:"finish_reason"`
				Message struct {
					Content string
					Calls   []json.RawMessage `json:"tool_calls"`
				}
			}
		}
		e = json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(&reply)
		res.Body.Close()
		if e != nil || len(reply.Choices) == 0 {
			return nil, errRemote
		}
		answer.StopReason = reply.Choices[0].Finish
		msg := reply.Choices[0].Message
		if len(msg.Calls) == 0 {
			if len(answer.ToolCalls) == 0 {
				answer.Reply = msg.Content
			} else {
				answer.Answer = msg.Content
			}
			return &answer, nil
		}
		if p.opts.ToolHandler == nil || len(msg.Calls)+len(answer.ToolCalls) > 24 {
			return nil, errRemote
		}
		msgs = append(msgs, obj{"role": "assistant", "content": msg.Content, "tool_calls": msg.Calls})
		for _, raw := range msg.Calls {
			var call struct {
				ID       string
				Function struct{ Name, Arguments string }
			}
			var params map[string]any
			if json.Unmarshal(raw, &call) != nil || call.ID == "" || !allowed[call.Function.Name] || json.Unmarshal([]byte(call.Function.Arguments), &params) != nil {
				return nil, errRemote
			}
			tc := ai.ToolCall{ID: call.ID, Name: call.Function.Name, Input: params}
			tc.Result = p.opts.ToolHandler(ctx, tc).Content
			answer.ToolCalls = append(answer.ToolCalls, tc)
			msgs = append(msgs, obj{"role": "tool", "tool_call_id": tc.ID, "content": tc.Result})
		}
	}
	return nil, errors.New("external model exceeded tool limit")
}
