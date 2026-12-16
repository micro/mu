package wallet

import (
	"context"
	"strings"
	"testing"

	"mu/internal/service"
)

func TestSeparateWalletKeys(t *testing.T) {
	ctx, personal := setupWallet(t)
	owner := service.AccountFrom(ctx)
	address := func(c context.Context, name string) string {
		var out AddressResponse
		if err := (Server{}).Address(c, &AddressRequest{Name: name}, &out); err != nil {
			t.Fatal(err)
		}
		return out.Address
	}
	first := service.WithWalletAgent(ctx, "a")
	second := service.WithWalletAgent(ctx, "b")
	if _, _, err := spendAccount(first); err == nil {
		t.Fatal("unfunded agent borrowed personal wallet")
	}
	named := address(ctx, "Research")
	one, two := address(first, ""), address(second, "")
	other := address(service.WithAccount(t.Context(), owner+"-other"), "research")
	if len(map[string]bool{personal.Address: true, one: true, two: true, named: true, other: true}) != 5 {
		t.Fatal("shared address")
	}
	if address(ctx, "research") != named || address(ctx, "") != personal.Address || address(first, "") != one {
		t.Fatal("unstable")
	}
	if _, err := selectWallet(first, owner, "research", false); err == nil {
		t.Fatal("overrode agent")
	}
	if _, _, err := spendAccount(service.WithWalletAgent(ctx, "!unresolved")); err == nil {
		t.Fatal("orphan credential")
	}
	id, w, err := spendAccount(first)
	if err != nil || w.Address != one || id != owner {
		t.Fatal("wrong signer or budget")
	}
	before := AgentNames
	defer func() { AgentNames = before }()
	AgentNames = func(string) map[string]string { return map[string]string{"a": "<Research>"} }
	page := addressCards(owner)
	if !strings.Contains(page, one) || !strings.Contains(page, two) || !strings.Contains(page, "&lt;Research&gt;") || strings.Contains(page, w.PrivateKey) || strings.Contains(page, other) {
		t.Fatal("address list")
	}
	AgentNames = nil
	DeleteBaseWallet(owner)
	if For(owner) != nil || addressCards(owner) != "" || address(service.WithAccount(t.Context(), owner+"-other"), "research") != other {
		t.Fatal("teardown")
	}
}
