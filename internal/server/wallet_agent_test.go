package server

import (
	"mu/agent"
	"mu/internal/auth"
	"mu/internal/service"
	"net/http/httptest"
	"testing"
)

func TestBindAgentWallet(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	owner := "agent-test-wallet"
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true})
	defer auth.RemoveAccountForTest(owner)
	a, secret, err := agent.CreateAgent(owner, "Wallet Test", "hosted", "Test", "", nil, true)
	if err != nil {
		t.Fatal(err)
	}
	defer agent.RemoveAgent(owner, a.ID)
	r := httptest.NewRequest("POST", "/mcp", nil)
	r.Header.Set("Authorization", "Bearer "+secret)
	tok := auth.TokenFromRequest(r)
	if service.WalletAgent(bindWalletAgent(r, tok).Context()) != a.ID {
		t.Fatal("wrong wallet binding")
	}
	if service.WalletAgent(bindWalletAgent(r, &auth.Token{Account: owner, Name: "agent: Wallet Test", ID: "unknown"}).Context()) != "!unresolved" {
		t.Fatal("orphan token got primary wallet")
	}
}
