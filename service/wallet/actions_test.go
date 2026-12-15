package wallet

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"

	"net/http"
	"strings"
	"testing"

	"mu/internal/service"
)

const merchant = "0x9a717EFF039622231C65ADbF7B2A002b544b06A9"

type mockTransport func(*http.Request) *http.Response

func (m mockTransport) RoundTrip(r *http.Request) (*http.Response, error) { return m(r), nil }
func response(code int, body string) *http.Response {
	return &http.Response{StatusCode: code, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}
}
func setupWallet(t *testing.T) (context.Context, *BaseWallet) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("X402_MAX_SPEND", "1000000")
	t.Setenv("X402_DAILY_SPEND", "1000000")
	bw, err := EnsureFor(t.Name())
	if err != nil {
		t.Fatal(err)
	}
	return service.WithAccount(t.Context(), t.Name()), bw
}
func TestFetch(t *testing.T) {
	ctx, bw := setupWallet(t)
	const endpoint = "https://example.com/paid"
	in := FetchRequest{URL: endpoint, Method: "POST", Body: `{"text":"hello"}`, MaxAtomic: "50000"}
	var out SpendResponse
	if (Server{}).Fetch(t.Context(), &in, &out) == nil {
		t.Fatal("anonymous call")
	}
	old := marketClient.Transport
	defer func() { marketClient.Transport = old }()
	calls := 0
	marketClient.Transport = mockTransport(func(r *http.Request) *http.Response {
		calls++
		body, _ := io.ReadAll(r.Body)
		if r.URL.String() != endpoint || r.Method != "POST" || string(body) != in.Body || r.Header.Get("Authorization") != "" {
			t.Fatal("request changed")
		}
		sig := r.Header.Get("Payment-Signature")
		if sig == "" {
			res := response(402, "")
			res.Header.Set("Payment-Required", base64.StdEncoding.EncodeToString([]byte(`{"x402Version":2,"resource":{"url":"`+endpoint+`"},"accepts":[{"scheme":"exact","network":"eip155:8453","asset":"`+baseUSDC+`","amount":"50000","payTo":"`+merchant+`","extra":{"name":"USD Coin","version":"2"},"maxTimeoutSeconds":300}]}`)))
			return res
		}
		raw, _ := base64.StdEncoding.DecodeString(sig)
		var paid struct {
			Payload struct {
				Authorization authorization
				Signature     string
			}
		}
		if json.Unmarshal(raw, &paid) != nil || paid.Payload.Authorization.To != merchant || paid.Payload.Authorization.From != bw.Address || paid.Payload.Authorization.Value != "50000" || paid.Payload.Signature == "" {
			t.Fatal("incorrect signed payment")
		}
		res := response(200, "hello")
		res.Header.Set("Payment-Response", base64.StdEncoding.EncodeToString([]byte(`{"success":true,"network":"eip155:8453","transaction":"test"}`)))
		return res
	})
	in.MaxAtomic = "49999"
	if (Server{}).Fetch(ctx, &in, &out) == nil {
		t.Fatal("ignored cap")
	}
	in.MaxAtomic = "50000"
	if err := (Server{}).Fetch(ctx, &in, &out); err != nil || out.Quote == "" || out.USDC != "0.05" {
		t.Fatal(err, out)
	}
	in.Quote = out.Quote
	changed := in
	changed.Body = "{}"
	if (Server{}).Fetch(ctx, &changed, &out) == nil || calls != 2 {
		t.Fatal("changed body")
	}
	if err := (Server{}).Fetch(ctx, &in, &out); err != nil || out.Result != "hello" || out.Quote != "" || out.Transaction != "test" {
		t.Fatal(err, out)
	}
	if (Server{}).Fetch(ctx, &in, &out) == nil || calls != 3 {
		t.Fatal("replayed")
	}
}

func TestSend(t *testing.T) {
	ctx, _ := setupWallet(t)
	// Public test vector generated independently with Python eth-account.
	key := strings.Repeat("01", 32)
	address, _ := AddressFromPrivateKeyHex(key)
	walletMu.Lock()
	userWallets[t.Name()] = &BaseWallet{PrivateKey: key, Address: address}
	walletMu.Unlock()
	in := SendRequest{Recipient: merchant, AmountAtomic: "125000"}
	var out SpendResponse
	saved := rpcClient
	defer func() { rpcClient = saved }()
	broadcasts := 0
	rpcClient = &http.Client{Transport: mockTransport(func(r *http.Request) *http.Response {
		var req rpcRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		value := map[string]string{"eth_chainId": "0x2105", "eth_estimateGas": "0xc350", "eth_gasPrice": "0x186a0", "eth_getTransactionCount": "0x3"}[req.Method]
		if req.Method == "eth_sendRawTransaction" {
			broadcasts++
			raw, _ := hex.DecodeString(req.Params[0].(string)[2:])
			if hex.EncodeToString(keccak256(raw)) != "251dd330a0be2e050ad04ba485be438e2f317b4985ed837f692dbbcc6863605e" {
				t.Fatal("wrong transaction or signer")
			}
			value = "0x" + hex.EncodeToString(keccak256(raw))
		}
		if value == "" {
			t.Fatal(req.Method)
		}
		return response(200, `{"result":"`+value+`"}`)
	})}
	if err := (Server{}).Send(ctx, &in, &out); err != nil || broadcasts != 0 || out.Quote == "" || out.FeeNote == "" {
		t.Fatal(err, out)
	}
	in.Quote = out.Quote
	bad := in
	bad.AmountAtomic = "250000"
	if (Server{}).Send(ctx, &bad, &out) == nil {
		t.Fatal("changed amount accepted")
	}
	if err := (Server{}).Send(ctx, &in, &out); err != nil || out.Status != "broadcast" || out.Transaction == "" {
		t.Fatal(err, out)
	}
	if (Server{}).Send(ctx, &in, &out) == nil || broadcasts != 1 {
		t.Fatal("replay")
	}
}

func TestDiscover(t *testing.T) {
	old := searchClient.Transport
	defer func() { searchClient.Transport = old }()
	searchClient.Transport = mockTransport(func(r *http.Request) *http.Response {
		if r.URL.Host != "api.agentic.market" || r.URL.Query().Get("q") != "local weather" || r.Header.Get("Payment-Signature") != "" {
			t.Fatal(r.URL)
		}
		return response(200, `{"total":1,"services":[{"name":"Weather","endpoints":[{"method":"GET","url":"https://example.org/forecast","pricing":{"currency":"USDC","network":"Base","scheme":"exact","amount":"0.01"}},{"url":"https://example.org/unsupported"}]}]}`)
	})
	var out DiscoverResponse
	if err := (Server{}).Discover(service.WithAccount(t.Context(), "buyer"), &DiscoverRequest{Query: "local weather"}, &out); err != nil || len(out.Results) != 1 || out.Results[0].Price != "0.01" {
		t.Fatal(err, out)
	}
}

func TestQuoteBinding(t *testing.T) {
	var out SpendResponse
	digest := actionDigest("send", "example")
	if err := issue(t.Name(), spendQuote{digest: digest, response: SpendResponse{AmountAtomic: "1", Payer: "payer"}}, &out); err != nil {
		t.Fatal(err)
	}
	if _, err := consume("other", "payer", out.Quote, digest); err == nil {
		t.Fatal("another account")
	}
	if _, err := consume(t.Name(), "payer", out.Quote, actionDigest("fetch", "example")); err == nil {
		t.Fatal("changed action")
	}
	quotes.Lock()
	q := quotes.pending[t.Name()]
	q.response.Expires = 1
	quotes.pending[t.Name()] = q
	quotes.Unlock()
	if _, err := consume(t.Name(), "payer", out.Quote, digest); err == nil {
		t.Fatal("expired quote")
	}
}

func TestFetchDestinationGuards(t *testing.T) {
	ctx, _ := setupWallet(t)
	for _, endpoint := range []string{"http://example.com", "https://user@example.com/", "https://example.com:9999", "https://127.0.0.1/", "https://[::1]/", "https://169.254.169.254/"} {
		var out SpendResponse
		err := (Server{}).Fetch(ctx, &FetchRequest{URL: endpoint, MaxAtomic: "1"}, &out)
		if err == nil || out.Quote != "" {
			t.Fatal(endpoint, err)
		}
	}
	old := marketClient.Transport
	defer func() { marketClient.Transport = old }()
	n := 0
	marketClient.Transport = mockTransport(func(r *http.Request) *http.Response {
		n++
		res := response(302, "")
		res.Header.Set("Location", "https://other.example.com/")
		return res
	})
	var out SpendResponse
	if (Server{}).Fetch(ctx, &FetchRequest{URL: "https://example.com", MaxAtomic: "1"}, &out) == nil || n != 1 {
		t.Fatal("followed redirect")
	}
}
