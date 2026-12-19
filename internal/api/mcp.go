package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"time"

	"mu/internal/service"

	"mu/internal/auth"
	"mu/internal/usage"
	x402 "mu/x402/payment"
)

// MCP protocol version
const MCPVersion = "2025-03-26"

// JSON-RPC types
type jsonrpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      any             `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type jsonrpcResponse struct {
	JSONRPC string    `json:"jsonrpc"`
	ID      any       `json:"id"`
	Result  any       `json:"result,omitempty"`
	Error   *rpcError `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// MCP types
type mcpInitializeParams struct {
	ProtocolVersion string         `json:"protocolVersion"`
	ClientInfo      mcpClientInfo  `json:"clientInfo"`
	Capabilities    map[string]any `json:"capabilities"`
}

type mcpClientInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type mcpInitializeResult struct {
	ProtocolVersion string          `json:"protocolVersion"`
	ServerInfo      mcpServerInfo   `json:"serverInfo"`
	Capabilities    mcpCapabilities `json:"capabilities"`
}

type mcpServerInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type mcpCapabilities struct {
	Tools *mcpToolCapability `json:"tools,omitempty"`
}

type mcpToolCapability struct{}

type mcpToolsListResult struct {
	Tools []mcpTool `json:"tools"`
}

type mcpTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema mcpInputSchema `json:"inputSchema"`
}

type mcpInputSchema struct {
	Type       string                 `json:"type"`
	Properties map[string]mcpProperty `json:"properties,omitempty"`
	Required   []string               `json:"required,omitempty"`
}

type mcpProperty struct {
	Type        string `json:"type"`
	Description string `json:"description"`
}

type mcpToolCallParams struct {
	Name      string         `json:"name"`
	Arguments map[string]any `json:"arguments"`
}

type mcpToolResult struct {
	Content []mcpContent `json:"content"`
	IsError bool         `json:"isError,omitempty"`
}

type mcpContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// Tool defines an MCP tool with its HTTP mapping
type Tool struct {
	Name        string      `json:"name"`
	Aliases     []string    `json:"-"` // legacy names that still resolve to this tool (not shown in listings)
	Description string      `json:"description"`
	Title       string      `json:"title,omitempty"` // display title, if a caller sets one
	Icon        string      `json:"icon,omitempty"`
	Method      string      `json:"method,omitempty"`
	Path        string      `json:"path,omitempty"`
	Params      []ToolParam `json:"params,omitempty"`
	WalletOp    string      `json:"walletOp,omitempty"` // Wallet operation for credit gating (empty = included)
	// AccountOnly refuses a caller whose only identity is a paid wallet. Paying
	// proves funds, not accountability — mail_send is the case that matters,
	// because an anonymous funded wallet sending from this domain spends its
	// reputation and cannot be held to it.
	AccountOnly  bool `json:"-"`
	OperatorOnly bool `json:"-"`
	// RESTOnly marks an HTTP endpoint that is not an agent tool. REST paths are
	// resource-shaped (/news, /mail) while tools are service_method
	// (news_list, mail_inbox); the same capability legitimately appears in both
	// systems under different names, but it must not appear twice in the tool
	// list under two names. See restTools and mcpTools.
	RESTOnly   bool                                         `json:"-"`
	Handle     func(map[string]any) (string, error)         `json:"-"` // Optional direct handler (bypasses HTTP dispatch)
	HandleAuth func(map[string]any, string) (string, error) `json:"-"` // Like Handle but receives the account ID
	// HandleCall is HandleAuth with the call's context, and is preferred over it
	// when set. The context is what carries anything addressed to the gateway
	// rather than to the handler — today that is the caller's request id, which
	// is how a retry of a slow call is told apart from a second call. A door
	// with nothing to say leaves it empty and nothing changes.
	HandleCall func(context.Context, map[string]any, string) (string, error) `json:"-"`
	// HandleOpen is Handle with the call's context, for a tool that asks nobody
	// who is calling.
	HandleOpen func(context.Context, map[string]any) (string, error) `json:"-"`
	// OptionalAuth runs HandleAuth with an empty account rather than refusing
	// when there is no caller. For a tool that answers anyone but answers a
	// signed-in caller with more — index_search returns public content to a
	// guest and the caller's own on top of it. Without this the choice was
	// between refusing guests and never learning who is asking, and refusing
	// guests is what shipped, against the service's own declared design.
	OptionalAuth bool `json:"-"`
}

// QuotaCheck is called before executing a metered tool.
// It receives the HTTP request (for auth) and the wallet operation string.
// Returns (canProceed, creditCost, error).
// Set by main.go to wire in auth + wallet packages without import cycles.
var QuotaCheck func(r *http.Request, op string) (bool, int, error)

// GuestNewsSearch handles agent-initiated guest news_search calls without
// routing through the authenticated HTML/API search endpoint. It is wired by
// main.go to the news package so guest core-loop prompts can use the same live
// feed-backed provider path as signed-in users while MCP/REST quota gates stay
// unchanged.
var GuestNewsSearch func(query string) (string, error)

// ToolParam defines a parameter for an MCP tool
type ToolParam struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	Description string `json:"description"`
	Required    bool   `json:"required"`
}

// MCPWalletOp parses a JSON-RPC MCP request body and returns the wallet
// operation for a tools/call the caller can unlock by paying, or "" if the call
// is free, cannot be unlocked by paying, or is not a tools/call. Lets the HTTP
// layer gate x402 payments before dispatch, where auth and wallet are in scope.
//
// An account-only tool returns "" however it is priced, because a payment
// cannot buy the thing standing in the way. mail_send is the case: it is
// AccountOnly on purpose — a funded wallet is not accountable for this sending
// domain — and it is charged for external delivery, so the gate offered an
// anonymous caller a 402, took USDC on Base for it, and then refused the call
// for having no account. Money for nothing, and nowhere to complain, since the
// payer has no account to complain from.
//
// The charge still happens: service/mail checks and consumes mail_email
// itself once it knows who is sending. What is dropped is only the offer to
// sell entry to somebody who will be turned away at the door.
func MCPWalletOp(body []byte) string { return ToolWalletOp(mcpToolName(body)) }

// ToolWalletOp is the same question asked of a tool name rather than a
// JSON-RPC body, so a door that is not MCP can ask it.
//
// The split exists because the answers below are about the tool, and only the
// parsing above was ever about MCP. A second door that re-derived them would be
// a second price list and a second opinion about who may pay.
func ToolWalletOp(name string) string {
	tools := Tools()
	if name == "" {
		return ""
	}
	for i := range tools {
		if toolMatches(tools[i], name) {
			// AccountOnly, not NeedsAccount. The two were the same thing when
			// the only identity was a signed-in session: a scoped tool would
			// refuse an anonymous caller whatever they paid, so offering to
			// sell them entry was taking money for nothing.
			//
			// A wallet can identify itself now, and the auth gate upstream has
			// already turned away anyone who cannot — so a scoped tool that
			// reaches here has an identified caller, and charging them is
			// exactly right. Excluding scoped tools kept image generation, the
			// most obviously saleable thing here, unbuyable by the agents this
			// endpoint is for.
			//
			// AccountOnly still returns nothing, because there the account is
			// the point and no payment substitutes for it.
			if tools[i].AccountOnly {
				return ""
			}
			return tools[i].WalletOp
		}
	}
	return ""
}

// MCPToolNeedsAuth reports whether a tools/call in this JSON-RPC body names a
// tool that requires an authenticated caller.
//
// The HTTP layer needs this to answer an unauthenticated call with a 401 and a
// WWW-Authenticate pointing at the resource metadata, which is how an MCP
// client discovers that it should start an OAuth flow. Without the challenge
// the discovery documents are never fetched, so the standard way of connecting
// silently does not work.
//
// Public tools stay anonymous: a challenge on those would make news and weather
// unreachable without an account, which is the opposite of the point.
func MCPToolNeedsAuth(body []byte) bool { return ToolNeedsAuth(mcpToolName(body)) }

// ToolNeedsAuth is the same question asked of a tool name. See ToolWalletOp for
// why the two halves are separate.
func ToolNeedsAuth(name string) bool {
	tools := Tools()
	if name == "" {
		return false
	}
	for i := range tools {
		if !toolMatches(tools[i], name) {
			continue
		}
		if tools[i].OptionalAuth {
			return false // answers a guest, so must not send them to sign in
		}
		if tools[i].HandleAuth != nil || tools[i].AccountOnly {
			return true
		}
		// Path-backed tools authenticate inside their own HTTP handler, so
		// neither flag is set on them — mail_inbox is one. Their service knows,
		// though: a scoped service is closed to callers with no account, and
		// that is declared once in the Spec.
		return service.AccountScoped(serviceOf(tools[i].Name))
	}
	return false
}

// mcpToolName returns the tool a JSON-RPC body is calling, or "" if the body is
// not a tools/call at all.
func mcpToolName(body []byte) string {
	var req struct {
		Method string `json:"method"`
		Params struct {
			Name string `json:"name"`
		} `json:"params"`
	}
	if err := json.Unmarshal(body, &req); err != nil || req.Method != "tools/call" {
		return ""
	}
	return req.Params.Name
}

// toolMatches reports whether name is the tool's canonical name or one of its
// legacy aliases. Aliases let a renamed tool keep resolving old callers (agent
// shortcuts, existing integrations) without appearing in listings.
func toolMatches(t Tool, name string) bool {
	if t.Name == name {
		return true
	}
	for _, a := range t.Aliases {
		if a == name {
			return true
		}
	}
	return false
}

// RegisterTool adds a tool to the MCP server.
// HasTool reports whether a tool of that name, or one of its aliases, is
// registered.
func HasTool(name string) bool {
	tools := Tools()
	for i := range tools {
		if toolMatches(tools[i], name) {
			return true
		}
	}
	return false
}

// Tools is the registry as it stands: every tool a client can call, in
// registration order. The handlers come with them, so this is the registry
// itself and not a description of it — treat the result as read-only.
func Tools() []Tool {
	toolsMu.RLock()
	defer toolsMu.RUnlock()
	out := make([]Tool, len(tools))
	copy(out, tools)
	return out
}

func RegisterTool(t Tool) {
	toolsMu.Lock()
	defer toolsMu.Unlock()
	tools = append(tools, t)
}

// RegisterToolWithAuth adds a tool that receives the authenticated account ID.
func RegisterToolWithAuth(t Tool, handler func(map[string]any, string) (string, error)) {
	t.HandleAuth = handler
	RegisterTool(t)
}

// RegisterToolWithCall adds a tool that receives the call's context as well as
// the authenticated account ID. See Tool.HandleCall.
func RegisterToolWithCall(t Tool, handler func(context.Context, map[string]any, string) (string, error)) {
	t.HandleCall = handler
	RegisterTool(t)
}

// RegisterToolOpen adds a tool anybody may call, with the call's context. Like
// RegisterTool, and unlike RegisterToolWithCall, it never asks who is calling.
func RegisterToolOpen(t Tool, handler func(context.Context, map[string]any) (string, error)) {
	t.HandleOpen = handler
	RegisterTool(t)
}

// idempotencyHeaders are the names a caller can use to say "this is a retry of
// a request I already sent, not a second one".
//
// Only an explicit header counts. The JSON-RPC id on the envelope is the
// obvious candidate and is deliberately not used: clients are free to number
// their requests however they like, and one that reuses id 1 for everything
// would have every call of an operation collapsed into the first. A header a
// caller had to go and set is a promise; a field they get for free is not.
var idempotencyHeaders = []string{"Idempotency-Key", "X-Idempotency-Key", "X-Request-Id"}

// callContext is the context a tool handler runs under, carrying whatever this
// door knows that the gateway needs. Never nil.
func callContext(r *http.Request) context.Context {
	if r == nil {
		return context.Background()
	}
	ctx := r.Context()
	if token := auth.TokenFromRequest(r); token != nil && token.Scoped() {
		ctx = service.WithRestrictedCaller(ctx)
	}
	for _, h := range idempotencyHeaders {
		if v := strings.TrimSpace(r.Header.Get(h)); v != "" {
			return service.WithRequest(ctx, v)
		}
	}
	return ctx
}

// ToolDescriptions returns a simple "- name: description" list of all tools,
// suitable for agent planning prompts.
func ToolDescriptions() string {
	tools := Tools()
	var sb strings.Builder
	for _, t := range tools {
		if t.Name == "" {
			continue
		}
		sb.WriteString(fmt.Sprintf("- %s: %s", t.Name, t.Description))
		if len(t.Params) > 0 {
			sb.WriteString(" (args: {")
			for i, p := range t.Params {
				if i > 0 {
					sb.WriteString(", ")
				}
				sb.WriteString(fmt.Sprintf(`"%s":"%s"`, p.Name, p.Type))
			}
			sb.WriteString("})")
		}
		sb.WriteString("\n")
	}
	return sb.String()
}

// tools is the list of MCP tools derived from API endpoints.
//
// Session establishment is deliberately absent. Signing up, logging in and
// reading back who you are are not capabilities a caller can be granted — they
// are how a caller comes to exist, and they belong to the HTTP boundary (the
// login form, /session, a Personal Access Token) and to the CLI. An agent never
// walks that path: it authenticates by holding a token a human issued, or by
// paying per request over x402, where there is no account to sign up for.
var toolsMu sync.RWMutex

var tools = []Tool{
	// REST-only: the resource endpoints behind the /news and /search pages. The
	// agent reaches the same capabilities as news_list and web_search, so these
	// are not tools — listing them would be the same thing twice under two names.
	{
		Name:        "news",
		RESTOnly:    true,
		Description: "Read the latest news feed",
		Method:      "GET",
		Path:        "/news",
	},
	{
		Name:        "search",
		RESTOnly:    true,
		Description: "Search the web",
		Method:      "GET",
		Path:        "/web",
		Params: []ToolParam{
			{Name: "query", Type: "string", Description: "Search query", Required: true},
		},
	},
}

// ExecuteToolAs calls a tool on behalf of a user account (no HTTP request needed).
// Creates a temporary session for auth. Used by background agents.
func ExecuteToolAs(accountID, name string, args map[string]any) (string, bool, error) {
	if name == "news_search" && GuestNewsSearch != nil {
		query := strings.TrimSpace(fmt.Sprintf("%v", args["query"]))
		if query == "" {
			return "query required", true, fmt.Errorf("query required")
		}
		text, err := GuestNewsSearch(query)
		return text, err != nil, err
	}

	// An internal session: in memory, gone when this call returns. CreateSession
	// wrote one to disk per tool call and never removed it, so every Discord
	// command and every agent step left a permanent, working credential in
	// sessions.json — and rewrote the file to add it.
	sess, err := auth.InternalSession(accountID)
	if err != nil {
		return "", true, fmt.Errorf("failed to create session: %v", err)
	}
	defer auth.EndSession(sess.Token)

	req, _ := http.NewRequest("POST", "/", nil)
	req.AddCookie(&http.Cookie{Name: "session", Value: sess.Token})
	req = req.WithContext(service.WithAgentRun(req.Context()))
	return ExecuteTool(req, name, args)
}

// walletIdentityPrefix namespaces a wallet address used as an account id.
// Account ids are usernames, which cannot contain a colon, so a wallet identity
// can never collide with one — and the prefix means any caller of
// AccountFrom can tell how the caller authenticated.
const walletIdentityPrefix = "x402:"

// IsWalletIdentity reports whether an account id is a paid wallet rather than a
// registered account.
func IsWalletIdentity(id string) bool {
	return strings.HasPrefix(id, walletIdentityPrefix)
}

// callerIdentity resolves who is calling: the signed-in account, or the wallet
// that paid for this request.
//
// The wallet address comes from a settled payment, so it is as authenticated as
// a session — only the key holder could have produced it. Before this, a paying
// agent was told "Authentication required" after it had already paid, which
// made every account-scoped tool unreachable to exactly the callers the MCP
// endpoint is for.
func callerIdentity(r *http.Request) (string, error) {
	if _, acc, err := auth.RequireSession(r); err == nil {
		return acc.ID, nil
	}
	if payer := WalletPayer(r); payer != "" {
		return walletIdentityPrefix + payer, nil
	}
	// A wallet that signed instead of paying. Identity used to arrive only with
	// a settled payment, which left every free account-scoped tool unreachable:
	// notes, files, docs and tasks cost nothing, so they never challenge, so no
	// payment settles, so the caller stayed anonymous and was refused. An agent
	// could not pay to identify itself for something that was free.
	//
	// The same address either way, so an agent that signs today and pays
	// tomorrow is the same caller with the same notes.
	if signer := WalletSigner(r); signer != "" {
		return walletIdentityPrefix + signer, nil
	}
	return "", fmt.Errorf("authentication required")
}

// WalletPayer is set by main.go to billing.PayerFrom, which reads the settled
// payment out of the request context. Wired there to keep this package free of
// a wallet import.
var WalletPayer = func(r *http.Request) string { return "" }

// WalletSigner verifies an Authorization: Wallet header and returns the address
// it proves. Wired alongside WalletPayer for the same reason — the signature
// maths belongs to the wallet, and this package only needs the answer.
var WalletSigner = func(r *http.Request) string { return "" }

// ExecuteTool calls a registered MCP tool with the given name and arguments,
// forwarding authentication from r. It does NOT check wallet quota — the caller
// is responsible for quota management.
// Returns the tool output text, whether the response is an error, and any Go error.
// queryAliases are the names a search term has been called. The catalogue used
// both: news_search, index_search, social_search and video_search took "query"
// while web_search, apps_search, images_search, places_search and quran_search
// took "q". An agent that learned one from the first tool it called got "No
// query provided." from the next — which is not a thing a caller can debug from
// the outside, since both tools advertise a correct schema for themselves.
//
// The schemas now all say "query". This accepts the old name so anything
// already calling with "q" — the CLI, a saved client config — keeps working.
var queryAliases = []string{"query", "q"}

// QueryArg reads a search term under either name, for handlers that receive
// args directly rather than through ExecuteTool.
func QueryArg(args map[string]any) string {
	for _, k := range queryAliases {
		if v, ok := args[k]; ok {
			if s := strings.TrimSpace(fmt.Sprintf("%v", v)); s != "" {
				return s
			}
		}
	}
	return ""
}

// normaliseArgs fills a declared parameter from an equivalent name the caller
// may have used. It never overwrites a value the caller actually supplied.
func normaliseArgs(tool Tool, args map[string]any) map[string]any {
	if args == nil {
		return args
	}
	for _, p := range tool.Params {
		if !contains(queryAliases, p.Name) {
			continue
		}
		if v, ok := args[p.Name]; ok && fmt.Sprintf("%v", v) != "" {
			continue
		}
		for _, alt := range queryAliases {
			if alt == p.Name {
				continue
			}
			if v, ok := args[alt]; ok && fmt.Sprintf("%v", v) != "" {
				args[p.Name] = v
				break
			}
		}
	}
	return args
}

// missingRequired names the first required parameter the caller left out.
//
// Without this a tool handler reads an empty string and returns prose — "No
// query provided." — as a successful result, so a caller cannot tell a bad call
// from an empty result set. A missing parameter is an error and must arrive as
// one.
func missingRequired(tool Tool, args map[string]any) string {
	for _, p := range tool.Params {
		if !p.Required {
			continue
		}
		v, ok := args[p.Name]
		if !ok || strings.TrimSpace(fmt.Sprintf("%v", v)) == "" {
			return p.Name
		}
	}
	return ""
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// toolSurface tells an operator where a tool call came from. Three things reach
// ExecuteTool and they are different kinds of load: an agent connected over
// MCP, a program calling the REST door, and Mu's own agent running a tool on
// somebody's behalf.
//
// It answered "agent" for everything that was not /mcp, so every REST call was
// filed as the assistant's. An operator reading usage would have seen this
// instance's own agent apparently getting busy, and no sign of the API at all.
func toolSurface(r *http.Request) string {
	if r == nil || r.URL == nil {
		return "agent"
	}
	switch {
	case r.URL.Path == "/mcp":
		return "mcp"
	case ToolDispatch(r.URL.Path):
		return "api"
	default:
		return "agent"
	}
}

// toolCaller is who to count the call against, empty for an unauthenticated
// one. A failure to identify is not an error here — it means guest.
func toolCaller(r *http.Request) string {
	if r == nil {
		return ""
	}
	caller, err := callerIdentity(r)
	if err != nil {
		return ""
	}
	return caller
}

func ExecuteTool(r *http.Request, name string, args map[string]any) (result string, failed bool, callErr error) {
	if r != nil {
		r = CredentialRequest(r)
	}
	started := time.Now()
	defer func() {
		outcome := "ok"
		if failed || callErr != nil {
			message := ""
			if callErr != nil {
				message = callErr.Error()
			}
			outcome = usage.FailureKind(0, message)
		}
		tokenID := ""
		if r != nil {
			if token := auth.TokenFromRequest(r); token != nil {
				tokenID = token.ID
			}
		}
		entry := usage.Activity{Surface: toolSurface(r), Operation: name, Account: toolCaller(r), TokenID: tokenID, Outcome: outcome, DurationMS: time.Since(started).Milliseconds()}
		if r != nil {
			entry.Host = r.Host
			entry.Path = r.URL.Path
		}
		entry.PaymentMethod = "anonymous"
		if r != nil && r.Context().Value(x402.X402ContextKey) == true {
			entry.PaymentMethod = "x402"
		} else if IsWalletIdentity(entry.Account) {
			entry.PaymentMethod = "wallet"
		} else if entry.Account != "" && entry.Account != "guest" {
			entry.PaymentMethod = "account"
		}
		usage.RecordActivity(entry)
	}()

	tools := Tools()
	var tool *Tool
	for i := range tools {
		if toolMatches(tools[i], name) {
			tool = &tools[i]
			break
		}
	}
	if tool == nil {
		name = "unknown tool"
		return "", true, fmt.Errorf("unknown tool")
	}

	name = tool.Name
	if tool.OperatorOnly {
		if !operatorAllowed(r) {
			return "operator authorization required", true, fmt.Errorf("operator authorization required")
		}
		r = r.WithContext(service.WithOperator(r.Context()))
	}
	// A scoped token reaches only the services it names.
	//
	// This is what makes an agent an agent rather than a copy of you: you hand
	// a program a credential, and the credential is smaller than your account.
	// Without the check here the scope would be a label on a settings page and
	// nothing else, since every branch below dispatches on the account alone.
	//
	// First, before the usage counter and before the argument check. A caller
	// who may not use a tool should learn that and nothing else — otherwise the
	// refusal doubles as a schema oracle ("db_list requires collection"), and a
	// call that never happened is counted as if it had.
	if err := checkTokenScope(r, tool.Name); err != nil {
		return err.Error(), true, err
	}

	// Count the call by tool name. Every MCP request is a POST to /mcp, so the
	// HTTP layer sees one endpoint for the whole protocol and can say nothing
	// about which tool is busy. Recorded under the canonical name, so an alias
	// does not look like a separate tool. See internal/usage.
	usage.Record(toolSurface(r), tool.Name, toolCaller(r))

	args = normaliseArgs(*tool, args)
	if missing := missingRequired(*tool, args); missing != "" {
		return fmt.Sprintf("%s is required", missing), true,
			fmt.Errorf("%s requires %s", tool.Name, missing)
	}

	if name == "news_search" && GuestNewsSearch != nil {
		if _, _, err := auth.RequireSession(r); err != nil {
			query := strings.TrimSpace(fmt.Sprintf("%v", args["query"]))
			if query == "" {
				return "query required", true, fmt.Errorf("query required")
			}
			text, err := GuestNewsSearch(query)
			return text, err != nil, err
		}
	}

	// Refuse a paid wallet on an account-only tool before any dispatch. This has
	// to sit above the branches: mail_send is a path-backed tool, so a guard
	// inside the HandleAuth branch would never have run for it — which is the
	// one tool the guard exists for.
	if tool.AccountOnly {
		if caller, err := callerIdentity(r); err == nil && IsWalletIdentity(caller) {
			return "This tool requires an account", true,
				fmt.Errorf("%s requires an account, not a paid wallet", tool.Name)
		}
	}

	if tool.HandleCall != nil || tool.HandleAuth != nil {
		// Auth-bound tools must never run without a server-validated identity.
		// There are two: a session, and a wallet that has paid for this request.
		// Both are server-validated — a session by the cookie or token, a wallet
		// by the facilitator having verified the signature and moved the funds.
		// Neither is ever taken from an argument or an unauthenticated header.
		caller, err := callerIdentity(r)
		if err != nil {
			if !tool.OptionalAuth {
				return "Authentication required", true, err
			}
			caller = "" // answer as a guest
		}
		if tool.HandleCall != nil {
			text, err := tool.HandleCall(callContext(r), args, caller)
			return text, err != nil, err
		}
		text, err := tool.HandleAuth(args, caller)
		return text, err != nil, err
	}

	if tool.HandleOpen != nil {
		text, err := tool.HandleOpen(callContext(r), args)
		return text, err != nil, err
	}

	if tool.Handle != nil {
		text, err := tool.Handle(args)
		return text, err != nil, err
	}

	path := tool.Path
	var bodyReader io.Reader

	if tool.Method == "GET" {
		query := url.Values{}
		for k, v := range args {
			query.Set(k, fmt.Sprintf("%v", v))
		}
		if len(query) > 0 {
			path += "?" + query.Encode()
		}
	} else {
		bodyJSON, _ := json.Marshal(args)
		bodyReader = strings.NewReader(string(bodyJSON))
	}

	internalReq, err := http.NewRequest(tool.Method, path, bodyReader)
	if err != nil {
		return "", true, fmt.Errorf("failed to create request: %v", err)
	}

	internalReq.Header.Set("Accept", "application/json")
	internalReq.Header.Set("Content-Type", "application/json")

	if c, err := r.Cookie("session"); err == nil {
		internalReq.AddCookie(c)
	}
	if auth := r.Header.Get("Authorization"); auth != "" {
		internalReq.Header.Set("Authorization", auth)
	}
	if token := r.Header.Get(TokenHeader); token != "" {
		internalReq.Header.Set(TokenHeader, token)
	}

	recorder := httptest.NewRecorder()
	http.DefaultServeMux.ServeHTTP(recorder, internalReq)

	isError := recorder.Code >= 400
	return recorder.Body.String(), isError, nil
}

// checkTokenScope refuses a tool outside the presented token's scope.
//
// Nil token means the caller authenticated some other way — a cookie session,
// or a settled payment — and is not confined. Unscoped tokens, which is every
// token issued before scopes existed, reach everything exactly as before.
//
// A tool with no service behind it (the platform verbs) is only reachable by an
// unscoped token. That is the conservative reading of a whitelist: somebody who
// said "this agent may use news and mail" did not say "and whatever else is not
// a service".
func checkTokenScope(r *http.Request, toolName string) error {
	if r == nil {
		return nil
	}
	tok := auth.TokenFromRequest(r)
	if tok == nil {
		return nil
	}
	permission := "read"
	if service.ChangingTool(toolName) {
		permission = "write"
	}
	if !tok.HasPermission(permission) {
		return fmt.Errorf("this token does not allow %s operations", permission)
	}
	if !tok.Scoped() {
		return nil
	}
	svc := serviceOf(toolName)
	if spec, ok := service.SpecFor(svc); ok && spec.FullAccount {
		return fmt.Errorf("this service requires full account access")
	}
	if svc == "" || !tok.AllowsService(svc) {
		return fmt.Errorf("this token is not scoped for %s", toolName)
	}
	return nil
}
