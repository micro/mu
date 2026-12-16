package wallet

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"sort"
	"strings"

	"mu/internal/service"
)

// AgentNames is wired by the server. IDs survive renames and credential rotation.
var AgentNames func(owner string) map[string]string

func subPrefix(owner string) string {
	return "@wallet:" + base64.RawURLEncoding.EncodeToString([]byte(owner)) + ":"
}

var walletName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,47}$`)

// Accounts and agents share the account spending ceiling, never their keys.
// No model-supplied field can override an agent binding.
func selectWallet(ctx context.Context, owner, name string, create bool) (*BaseWallet, error) {
	if owner == "" || service.AccountFrom(ctx) != owner || strings.HasPrefix(owner, "@wallet:") {
		return nil, errors.New("invalid wallet owner")
	}
	name = strings.ToLower(strings.TrimSpace(name))
	key := owner
	if agent := service.WalletAgent(ctx); agent != "" {
		if name != "" || agent == "!unresolved" {
			return nil, errors.New("agent wallet identity unavailable or overridden")
		}
		key = subPrefix(owner) + "agent:" + agent
	} else if name != "" {
		if !walletName.MatchString(name) {
			return nil, errors.New("use 1–48 letters, digits, underscores or hyphens for the wallet name")
		}
		prefix := subPrefix(owner) + "name:"
		key = prefix + name
		if create {
			return ensureKey(key, prefix)
		}
	}
	if create {
		return EnsureFor(key)
	}
	bw := For(key)
	if bw == nil {
		return nil, errors.New("request wallet_address first")
	}
	return bw, nil
}

// PrepareAgent creates an empty wallet without returning its private key.
func PrepareAgent(owner, id string) error {
	if owner == "" || id == "" {
		return errors.New("missing owner or agent")
	}
	_, err := EnsureFor(subPrefix(owner) + "agent:" + id)
	return err
}

// Keep detached keys recoverable after an agent is deleted. Never reuse a
// display name as a key or grant a new agent access to its predecessor.
func addressCards(owner string) string {
	prefix := subPrefix(owner)
	labels := map[string]string{}
	if AgentNames != nil {
		for id, label := range AgentNames(owner) {
			if id == "" {
				continue
			}
			key := "agent:" + id
			labels[key] = label
			if _, err := EnsureFor(prefix + key); err != nil {
				delete(labels, key)
			}
		}
	}
	loadWallets()
	addresses := map[string]string{}
	walletMu.RLock()
	for id, bw := range userWallets {
		if bw != nil && bw.Address != "" && strings.HasPrefix(id, prefix) {
			addresses[strings.TrimPrefix(id, prefix)] = bw.Address
		}
	}
	walletMu.RUnlock()
	var keys []string
	for k := range addresses {
		keys = append(keys, k)
	}
	if len(keys) == 0 {
		return ""
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString(`<section class="card page-stack"><h2>Additional wallets</h2><p>Send USDC on Base directly to each address. Agents pay from their own balance. The account’s daily spending limit still applies.</p>`)
	for _, key := range keys {
		label := labels[key]
		if label == "" {
			label = strings.TrimPrefix(key, "name:")
		}
		addr := html.EscapeString(addresses[key])
		fmt.Fprintf(&b, `<div><strong>%s</strong><p class="text-sm text-muted">%s</p><button type="button" class="cw-addr address-control" data-addr="%s" onclick="cwCopy(this)">%s</button><p><a href="/wallet/export?wallet=%s">Export private key</a></p></div>`, html.EscapeString(label), html.EscapeString(key), addr, addr, url.QueryEscape(key))
	}
	b.WriteString("</section>")
	return b.String()
}
