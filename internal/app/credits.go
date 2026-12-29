package app

import (
	"fmt"
	"net/http"
	"strings"

	"mu/internal/auth"
	"mu/internal/quota"
)

// LowBalance is the balance at or below which the banner warns. A handful of
// agent queries: enough warning to top up before anything breaks, not so much
// that the banner becomes wallpaper.
const LowBalance = 20

func formatCredits(n int) string {
	if n < 0 {
		n = 0
	}
	s := fmt.Sprintf("%d", n)
	if len(s) <= 3 {
		return s
	}
	out := ""
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			out += ","
		}
		out += string(c)
	}
	return out
}

// CreditsBanner invites a top-up when the viewer cannot pay for much.
//
// Empty is the case that matters: a new account has no credits, and until it
// has some the agent and every paid tool will refuse. Saying so on arrival is
// the difference between a product that looks broken and one that looks
// unstarted.
func CreditsBanner(r *http.Request) string {
	if r.URL.Path == "/groups" || (r.URL.Path == "/chat" && strings.HasPrefix(r.URL.Query().Get("id"), "group_")) {
		return ""
	}
	_, acc := auth.TrySession(r)
	return creditsBannerFor(acc, r.URL.Path)
}

// creditsBannerFor is the banner itself. It takes an account rather than a
// request because the home screen renders from an account with no request in
// hand — and the home screen is the first page a new user sees, so it is the
// one place the banner must not be missing.
//
// path may be empty when the caller does not know it; it only suppresses the
// banner on the page it would point at.
func creditsBannerFor(acc *auth.Account, path string) string {
	// Wait for a connection before inviting the user to top up.
	if acc == nil || acc.Admin || !quota.Charging() || !connected(acc) {
		return ""
	}
	balance := quota.BalanceOf(acc.ID)
	if balance > LowBalance {
		return ""
	}
	// Not on the account or billing pages: the balance and the top-up form are
	// already there, and a banner above them pointing at them reads as a fault.
	if strings.HasPrefix(path, "/account") || strings.HasPrefix(path, "/wallet") {
		return ""
	}

	headline, detail := "You're low on credits.", fmt.Sprintf(
		"%s left. Paid tools and the agent stop working at zero.", formatCredits(balance))
	if balance <= 0 {
		headline = "Top up to get started."
		detail = "Your balance is empty. The agent and paid tools need credits to run — " +
			"reading, listing and everything this instance stores stays free."
	}

	return `<div class="credits-banner">
<strong>` + headline + `</strong>
<span>` + detail + `</span>
<a href="/account/topup">Top up</a>
</div>`
}

// connected reports whether an account has a credential it could hand an agent.
func connected(acc *auth.Account) bool {
	return acc != nil && len(auth.ListTokens(acc.ID)) > 0
}
