package wallet

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"mu/internal/api"
	"mu/internal/safefetch"
	"mu/x402/payment"
)

// Only the public HTTPS request goes to the merchant. No cookies, proxy,
// account credentials, redirects or caller-controlled headers.
var marketClient = &http.Client{Timeout: 45 * time.Second, Transport: &http.Transport{
	DialContext: safefetch.DialPublic, MaxResponseHeaderBytes: 128 << 10, DisableKeepAlives: true,
}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

type SpendResponse struct {
	Status       string `json:"status"`
	Quote        string `json:"quote,omitempty" description:"One-use approval reference. Ask the user before confirming."`
	Expires      int64  `json:"expires,omitempty"`
	Payer        string `json:"payer"`
	Recipient    string `json:"recipient"`
	AmountAtomic string `json:"amount_atomic"`
	USDC         string `json:"usdc"`
	Network      string `json:"network"`
	FeeNote      string `json:"fee_note,omitempty"`
	Transaction  string `json:"transaction,omitempty"`
	Result       string `json:"result,omitempty"`
	Extensions   string `json:"extensions,omitempty"`
}

type spendQuote struct {
	response             SpendResponse
	digest               [32]byte
	offer                payment.PaymentRequirements
	resource, extensions map[string]any
	gas, gasPrice        uint64
}

var quotes = struct {
	sync.Mutex
	pending map[string]spendQuote
}{pending: make(map[string]spendQuote)}

// Bind exact arguments (including the body) without retaining user content.
// Limit outstanding challenges to one per account. A restart invalidates them.
func issue(id string, q spendQuote, out *SpendResponse) error {
	n, ok := new(big.Int).SetString(q.response.AmountAtomic, 10)
	if !ok || n.Sign() <= 0 || n.Cmp(maxSpendPerCall()) > 0 {
		return errors.New("invalid amount or above wallet per-call limit")
	}
	q.response.USDC = FormatUnits(n, 6)
	q.response.Network = "eip155:8453"
	q.response.Status = "approval_required"
	q.response.Quote = uuid.NewString()
	q.response.Expires = time.Now().Add(5 * time.Minute).Unix()
	quotes.Lock()
	defer quotes.Unlock()
	for k, v := range quotes.pending {
		if v.response.Expires <= time.Now().Unix() {
			delete(quotes.pending, k)
		}
	}
	quotes.pending[id] = q
	*out = q.response
	return nil
}

func consume(id, address, token string, digest [32]byte) (spendQuote, error) {
	quotes.Lock()
	defer quotes.Unlock()
	q, ok := quotes.pending[id]
	if !ok || q.response.Payer != address || token != q.response.Quote || q.digest != digest || q.response.Expires <= time.Now().Unix() {
		return spendQuote{}, errors.New("quote missing, expired, changed or already used; request a new quote and approval")
	}
	delete(quotes.pending, id)
	q.response.Quote = ""
	q.response.Expires = 0
	return q, nil
}

func spendAccount(ctx context.Context) (string, *BaseWallet, error) {
	id, err := caller(ctx)
	if err != nil || api.IsWalletIdentity(id) {
		return "", nil, errors.New("sign in to use your Micro wallet")
	}
	bw, err := selectWallet(ctx, id, "", false)
	if err != nil {
		return "", nil, err
	}
	if bw == nil {
		return "", nil, errors.New("set up wallet_address first")
	}
	return id, bw, nil
}

func actionDigest(action string, input any) [32]byte {
	b, _ := json.Marshal(input)
	return sha256.Sum256(append([]byte(action), b...))
}

func validRecipient(s, payer string) bool {
	if len(s) != 42 || !strings.HasPrefix(s, "0x") || strings.EqualFold(s, payer) || strings.EqualFold(s, baseUSDC) {
		return false
	}
	b, err := hex.DecodeString(s[2:])
	if err != nil || new(big.Int).SetBytes(b).Sign() == 0 {
		return false
	}
	// Mixed-case addresses must have a valid EIP-55 checksum.
	lower := strings.ToLower(s[2:])
	if lower == s[2:] || strings.ToUpper(lower) == s[2:] {
		return true
	}
	hash := hex.EncodeToString(keccak256([]byte(lower)))
	for i, ch := range s[2:] {
		if ch >= '0' && ch <= '9' {
			continue
		}
		if (ch >= 'A' && ch <= 'F') != (hash[i] >= '8') {
			return false
		}
	}
	return true
}
