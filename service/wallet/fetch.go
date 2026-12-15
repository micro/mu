package wallet

import (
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

	"mu/x402/payment"
)

type FetchRequest struct {
	URL       string `json:"url" required:"true" description:"Public HTTPS x402 endpoint including query"`
	Method    string `json:"method" description:"GET (default) or POST"`
	Body      string `json:"body" description:"JSON for POST, sent on the initial unsigned request as well"`
	MaxAtomic string `json:"max_atomic" required:"true" description:"Maximum Base USDC millionths, e.g. 50000 for $0.05"`
	Quote     string `json:"quote" description:"Omit to get price. Supply once only after explicit user approval of URL, request, recipient and price."`
}

func (Server) Fetch(ctx context.Context, in *FetchRequest, out *SpendResponse) error {
	id, bw, err := spendAccount(ctx)
	if err != nil {
		return err
	}
	u, err := url.Parse(in.URL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || len(in.URL) > 4096 || u.Port() != "" && u.Port() != "443" {
		return errors.New("use a public HTTPS endpoint on port 443")
	}
	method := strings.ToUpper(in.Method)
	if method == "" {
		method = "GET"
	}
	if len(in.Body) > 512<<10 || method != "GET" && method != "POST" || method == "GET" && in.Body != "" || in.Body != "" && !json.Valid([]byte(in.Body)) {
		return errors.New("expected GET without a body or POST with optional JSON")
	}
	cap, ok := new(big.Int).SetString(in.MaxAtomic, 10)
	if !ok || cap.Sign() <= 0 || cap.String() != in.MaxAtomic {
		return errors.New("max_atomic must be a positive decimal integer")
	}
	req, err := http.NewRequestWithContext(ctx, method, in.URL, strings.NewReader(in.Body))
	if err != nil {
		return err
	}
	if method == "POST" {
		req.Header.Set("Content-Type", "application/json")
	}
	args := *in
	args.Quote = ""
	digest := actionDigest("fetch", args)
	if in.Quote == "" {
		res, err := marketClient.Do(req)
		if err != nil {
			return err
		}
		defer res.Body.Close()
		if res.StatusCode != 402 {
			return fmt.Errorf("HTTP %d without x402 challenge; no wallet payment sent, check server outcome before repeating", res.StatusCode)
		}
		raw, err := base64.StdEncoding.DecodeString(res.Header.Get("Payment-Required"))
		var ch struct {
			X402Version          int
			Accepts              []json.RawMessage
			Resource, Extensions map[string]any
		}
		if err != nil || json.Unmarshal(raw, &ch) != nil || ch.X402Version != 2 {
			return errors.New("expected an x402 v2 PAYMENT-REQUIRED header")
		}
		base := *u
		base.RawQuery = ""
		base.ForceQuery = false
		if ch.Resource["url"] != in.URL && ch.Resource["url"] != base.String() {
			return errors.New("challenge resource differs from requested endpoint")
		}
		for _, rawOffer := range ch.Accepts {
			var a payment.PaymentRequirements
			if json.Unmarshal(rawOffer, &a) != nil {
				continue
			}
			n, ok := new(big.Int).SetString(a.Amount, 10)
			if !ok || n.Sign() <= 0 || n.String() != a.Amount || n.Cmp(cap) > 0 || a.Scheme != "exact" || a.Network != "eip155:8453" || !strings.EqualFold(a.Asset, baseUSDC) || a.MaxAmountRequired != "" || a.Extra["name"] != "USD Coin" || a.Extra["version"] != "2" || a.MaxTimeoutSeconds <= 0 || a.MaxTimeoutSeconds > 3600 || !validRecipient(a.PayTo, bw.Address) {
				continue
			}
			return issue(id, spendQuote{digest: digest, offer: a, resource: ch.Resource, extensions: ch.Extensions, response: SpendResponse{Payer: bw.Address, Recipient: a.PayTo, AmountAtomic: a.Amount}}, out)
		}
		return errors.New("no supported exact Base USDC offer within max_atomic")
	}
	q, err := consume(id, bw.Address, in.Quote, digest)
	if err != nil {
		return err
	}
	amount, _ := new(big.Int).SetString(q.offer.Amount, 10)
	if err = checkAndRecordSpend(id, amount); err != nil {
		return err
	}
	sig, err := SignX402PaymentWithContext(bw, q.offer, q.resource, q.extensions)
	if err != nil {
		return err
	}
	req.Header.Set(payment.HeaderPaymentV2, sig)
	res, err := marketClient.Do(req)
	if err != nil {
		return errors.New("payment outcome unknown; check wallet and do not retry")
	}
	defer res.Body.Close()
	receipt, _ := settlementFromHeaders(res.Header)
	if receipt == nil || receipt.Network != q.offer.Network || receipt.Payer != "" && !strings.EqualFold(receipt.Payer, bw.Address) {
		return errors.New("unconfirmed settlement; check wallet and do not retry")
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, (1<<20)+1))
	if err != nil || len(body) > 1<<20 || res.StatusCode/100 != 2 {
		return fmt.Errorf("merchant reported payment %s but result unavailable; do not retry", receipt.Transaction)
	}
	*out = q.response
	out.Status = "merchant_reported_settlement"
	out.Transaction = receipt.Transaction
	out.Result = string(body)
	out.Extensions = res.Header.Get("Extension-Responses")
	return nil
}
