package wallet

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"sync"
)

type SendRequest struct {
	Recipient    string `json:"recipient" required:"true" description:"Recipient 0x address on Base mainnet"`
	AmountAtomic string `json:"amount_atomic" required:"true" description:"USDC millionths, e.g. 50000 for $0.05"`
	Quote        string `json:"quote" description:"Omit for fee estimate. Only provide after explicit user approval of recipient, amount and ETH fees."`
}

func rpcUint(method string, params ...any) (uint64, error) {
	raw, err := rpcCall(method, params...)
	if err != nil {
		return 0, err
	}
	var value string
	if json.Unmarshal(raw, &value) != nil || !strings.HasPrefix(value, "0x") {
		return 0, errors.New("invalid Base RPC quantity")
	}
	return strconv.ParseUint(value[2:], 16, 64)
}

var sendMu sync.Mutex

// Only a fixed ERC-20 transfer on Base. The caller cannot supply contract,
// transaction data, chain, signer or nonce.
func (Server) Send(ctx context.Context, in *SendRequest, out *SpendResponse) error {
	id, bw, err := spendAccount(ctx)
	if err != nil {
		return err
	}
	amount, ok := new(big.Int).SetString(in.AmountAtomic, 10)
	if !ok || amount.Sign() <= 0 || amount.BitLen() > 256 || amount.String() != in.AmountAtomic || amount.Cmp(maxSpendPerCall()) > 0 || !validRecipient(in.Recipient, bw.Address) {
		return errors.New("invalid recipient or USDC amount exceeds wallet limit")
	}
	chain, err := rpcUint("eth_chainId")
	if err != nil || chain != 8453 || expectedChain() != 8453 {
		return errors.New("wallet_send requires Base mainnet")
	}
	data := append([]byte{0xa9, 0x05, 0x9c, 0xbb}, leftPad32(addrBytes(in.Recipient))...)
	data = append(data, leftPad32(amount.Bytes())...)
	args := *in
	args.Quote = ""
	digest := actionDigest("send", args)
	if in.Quote == "" {
		gas, err := rpcUint("eth_estimateGas", map[string]string{"from": bw.Address, "to": baseUSDC, "data": "0x" + hex.EncodeToString(data)})
		if err != nil || gas < 21000 || gas > 150000 {
			return errors.New("cannot estimate USDC transfer; check USDC and ETH balances")
		}
		price, err := rpcUint("eth_gasPrice")
		if err != nil || price == 0 || price > 1_000_000_000 {
			return errors.New("Base gas price unavailable or too high")
		}
		gas += gas / 5
		price += price / 5
		fee := FormatUnits(new(big.Int).SetUint64(gas*price), 18)
		return issue(id, spendQuote{digest: digest, gas: gas, gasPrice: price, response: SpendResponse{Payer: bw.Address, Recipient: in.Recipient, AmountAtomic: in.AmountAtomic, FeeNote: "Up to " + fee + " ETH for execution plus additional Base network fees including L1 data. Requires ETH on Base."}}, out)
	}
	sendMu.Lock()
	defer sendMu.Unlock()
	nonce, err := rpcUint("eth_getTransactionCount", bw.Address, "pending")
	if err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	q, err := consume(id, bw.Address, in.Quote, digest)
	if err != nil {
		return err
	}
	raw, err := signedTransfer(bw, nonce, q.gasPrice, q.gas, data)
	if err != nil {
		return err
	}
	if err = checkAndRecordSpend(id, amount); err != nil {
		return err
	}
	hash := "0x" + hex.EncodeToString(keccak256(raw))
	result, err := rpcCall("eth_sendRawTransaction", "0x"+hex.EncodeToString(raw))
	var tx string
	if err != nil || json.Unmarshal(result, &tx) != nil || !strings.EqualFold(tx, hash) {
		return fmt.Errorf("broadcast unconfirmed; check %s on Base before any further action, do not retry", hash)
	}
	*out = q.response
	out.Status = "broadcast"
	out.Transaction = hash
	return nil
}

// EIP-155 replay-protected legacy transaction. Gas price and gas limit come
// from the stored quote, so the execution fee cannot increase after approval.
func signedTransfer(bw *BaseWallet, nonce, price, gas uint64, data []byte) ([]byte, error) {
	key, err := hex.DecodeString(strings.TrimPrefix(bw.PrivateKey, "0x"))
	if err != nil || len(key) != 32 || !strings.EqualFold(addressFromPrivateKey(key), bw.Address) {
		return nil, errors.New("invalid wallet key")
	}
	const chain = uint64(8453)
	uintBytes := func(n uint64) []byte { return new(big.Int).SetUint64(n).Bytes() }
	encode := func(v uint64, r, s []byte) []byte {
		return rlpFields(uintBytes(nonce), uintBytes(price), uintBytes(gas), addrBytes(baseUSDC), nil, data, uintBytes(v), r, s)
	}
	unsigned := encode(chain, nil, nil)
	r, s, v, err := ecdsaSign(keccak256(unsigned), key)
	if err != nil {
		return nil, err
	}
	return encode(chain*2+35+uint64(v), r.Bytes(), s.Bytes()), nil
}
