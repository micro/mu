package app

import (
	"strings"
	"testing"

	"mu/internal/auth"
	"mu/internal/quota"
)

func TestHeaderCreditShortcut(t *testing.T) {
	enabled, balance := quota.Enabled, quota.Balance
	defer func() { quota.Enabled, quota.Balance = enabled, balance }()
	quota.Enabled = func() bool { return true }
	quota.Balance = func(id string) int {
		if id == "reader" {
			return 2345
		}
		return 0
	}
	for _, tc := range []struct {
		acc  *auth.Account
		want string
	}{
		{nil, ""}, {&auth.Account{ID: "reader"}, "2,345 credits"}, {&auth.Account{ID: "new"}, "0 credits"}, {&auth.Account{ID: "operator", Admin: true}, "0 credits"},
	} {
		page := ConsoleHTML("Apps", "", tc.acc)
		if tc.want == "" {
			if strings.Contains(page, "head-wallet") {
				t.Fatal("guest sees balance")
			}
			continue
		}
		if !strings.Contains(page, `href="/account/topup"`) || !strings.Contains(page, `aria-label="`+tc.want+`. Top up"`) {
			t.Fatal(tc.want)
		}
	}
	quota.Enabled = func() bool { return false }
	if headBalance(&auth.Account{ID: "reader"}) != "" {
		t.Fatal("billing disabled")
	}
}
