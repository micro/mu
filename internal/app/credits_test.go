package app

import (
	"strings"
	"testing"

	"mu/internal/auth"
	"mu/internal/quota"
)

func TestMeteredWorkspaceHeader(t *testing.T) {
	enabled, balance := quota.Enabled, quota.Balance
	defer func() { quota.Enabled, quota.Balance = enabled, balance }()
	quota.Enabled = func() bool { return true }
	quota.Balance = func(string) int { return 1250 }
	page := ConsoleHTML("Studio", "", &auth.Account{ID: "reader"}, "/studio")
	_, rest, ok := strings.Cut(page, "<header>")
	header, _, end := strings.Cut(rest, "</header>")
	if !ok || !end || !strings.Contains(header, `class="brand"`) || !strings.Contains(header, `class="account-menu"`) || strings.Contains(header, "/account/topup") || !strings.Contains(header, `href="/studio" class="mobile-destination"`) {
		t.Fatal("expected a simple brand and avatar header")
	}
	if !strings.Contains(page, `href="/studio" aria-current="page"`) {
		t.Fatal("Studio missing from main navigation")
	}
}
