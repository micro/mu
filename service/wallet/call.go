package wallet

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"time"

	"mu/internal/api"
	"mu/internal/quota"
	"mu/internal/service"
	"mu/internal/settings"
	"mu/x402/payment"
)

type CallRequest struct {
	Name      string `json:"name,omitempty" description:"Optional named wallet, only with explicit approval. Omit for an agent's bound wallet or the personal default."`
	Transport string `json:"transport,omitempty" description:"mcp (default) or rest for a JSON POST to the tool’s public /api/v1 route. Obtain approval for the chosen transport."`
	Tool      string `json:"tool" required:"true" description:"Registered tool on the configured x402 host"`
	Arguments string `json:"arguments" required:"true" description:"Tool arguments as a JSON object string"`
	MaxCents  int    `json:"max_cents" required:"true" description:"User-approved maximum USDC cents for this one call"`
}
type CallResponse struct {
	Result       string `json:"result"`
	AmountAtomic string `json:"amount_atomic" description:"USDC paid in millionths"`
	Transaction  string `json:"transaction"`
	Network      string `json:"network"`
	Payer        string `json:"payer"`
	Extensions   string `json:"extensions,omitempty"`
}

func (Server) Call(ctx context.Context, in *CallRequest, out *CallResponse) error {
	id, err := caller(ctx)
	if err != nil {
		return err
	}
	var args map[string]json.RawMessage
	if in.MaxCents <= 0 || strings.TrimSpace(in.Tool) == "" || strings.HasPrefix(strings.ToLower(in.Tool), "wallet_") || json.Unmarshal([]byte(in.Arguments), &args) != nil || args == nil {
		return errors.New("provide a non-wallet tool, a JSON object and a positive max_cents")
	}
	op := api.ToolWalletOp(in.Tool)
	t, ok := api.ToolByName(in.Tool)
	if ((op == "" || !quota.Metered(op)) && (!ok || !api.PublicX402Tool(t))) || service.DestructiveTool(in.Tool) {
		return errors.New("select a paid tool on this instance")
	}
	host := strings.TrimSuffix(strings.TrimSpace(settings.Get("X402_HOST")), "/")
	if !strings.Contains(host, "://") {
		host = "https://" + host
	}
	u, err := url.Parse(host)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("configure an HTTPS X402_HOST")
	}
	path := "/mcp"
	switch in.Transport {
	case "", "mcp":
	case "rest":
		path = api.RESTPrefix + strings.Replace(in.Tool, "_", "/", 1)
		if !ok || t.Name != in.Tool || !api.PublicX402Tool(t) || api.RESTToolName(path) != in.Tool || url.PathEscape(in.Tool) != in.Tool || strings.ContainsAny(in.Tool, "./") {
			return errors.New("select a public REST tool on this instance")
		}
	default:
		return errors.New("transport must be mcp or rest")
	}
	endpoint := "https://" + u.Host + path
	bw, err := selectWallet(ctx, id, in.Name, false)
	if err != nil {
		return err
	}
	if bw == nil {
		return errors.New("use wallet_address to set up your Micro wallet first")
	}
	data := []byte(in.Arguments)
	if in.Transport != "rest" {
		data, err = json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": in.Tool, "arguments": args}})
		if err != nil {
			return err
		}
	}
	// Never forward account credentials or a signed payment to a redirect.
	client := &http.Client{Timeout: 60 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	post := func(signature string) (*http.Response, error) {
		r, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		r.Header.Set("Content-Type", "application/json")
		if signature != "" {
			r.Header.Set(payment.HeaderPaymentV2, signature)
		}
		return client.Do(r)
	}
	challenge, err := post("")
	if err != nil {
		return err
	}
	body, err := io.ReadAll(io.LimitReader(challenge.Body, 1<<20))
	challenge.Body.Close()
	if err != nil {
		return err
	}
	if challenge.StatusCode != 402 {
		return fmt.Errorf("expected a payment challenge, received HTTP %d", challenge.StatusCode)
	}
	if in.Transport == "rest" {
		body, err = base64.StdEncoding.DecodeString(challenge.Header.Get("Payment-Required"))
		var version struct{ X402Version int }
		if err != nil || json.Unmarshal(body, &version) != nil || version.X402Version != 2 {
			return errors.New("expected an x402 v2 PAYMENT-REQUIRED header")
		}
	}
	req, resource, extensions, err := choosePayableChallenge(body)
	if err != nil {
		return err
	}
	amount, ok := new(big.Int).SetString(req.Amount, 10)
	limit := new(big.Int).Mul(big.NewInt(int64(in.MaxCents)), big.NewInt(10000))
	if !ok || amount.Sign() <= 0 || amount.Cmp(limit) > 0 || !validCallPrice(req, bw.Address) || resource["url"] != endpoint {
		return errors.New("quote exceeds max_cents or is not a valid Base USDC quote from the configured service")
	}
	if err := checkAndRecordSpend(id, amount); err != nil {
		return err
	}
	sig, err := SignX402PaymentWithContext(bw, req, resource, extensions)
	if err != nil {
		return err
	}
	res, err := post(sig)
	if err != nil {
		return fmt.Errorf("payment outcome unknown, check wallet before retrying: %w", err)
	}
	defer res.Body.Close()
	receipt, problem := settlementFromHeaders(res.Header)
	if receipt == nil || receipt.Network != req.Network || (receipt.Payer != "" && !strings.EqualFold(receipt.Payer, bw.Address)) {
		return fmt.Errorf("unconfirmed settlement (HTTP %d), check wallet before retrying: %s", res.StatusCode, problem)
	}
	body, err = io.ReadAll(io.LimitReader(res.Body, 2<<20))
	var result string
	var parseErr error
	if in.Transport == "rest" {
		if json.Valid(body) {
			result = string(body)
		}
	} else {
		result, parseErr = parseToolResult(body)
	}
	if res.StatusCode/100 != 2 || err != nil || parseErr != nil || result == "" {
		return fmt.Errorf("payment settled (%s) but missing tool result, do not retry", receipt.Transaction)
	}
	*out = CallResponse{Result: result, AmountAtomic: req.Amount, Transaction: receipt.Transaction, Network: receipt.Network, Payer: bw.Address, Extensions: res.Header.Get("Extension-Responses")}
	return nil
}

func validCallPrice(r payment.PaymentRequirements, payer string) bool {
	recipient := strings.TrimSpace(settings.Get("X402_PAY_TO"))
	return r.Scheme == "exact" && r.Network == "eip155:8453" && r.MaxAmountRequired == "" &&
		strings.EqualFold(r.Asset, "0x833589fCD6eDb6E08f4c7C32D4f71b54bdA02913") && r.Extra["name"] == "USD Coin" && r.Extra["version"] == "2" &&
		r.MaxTimeoutSeconds > 0 && r.MaxTimeoutSeconds <= 60 && len(recipient) == 42 && strings.EqualFold(r.PayTo, recipient) && !strings.EqualFold(r.PayTo, payer)
}
