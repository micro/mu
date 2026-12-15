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
	// Suppressed while there is nothing connected — ConnectBanner is showing,
	// and "top up" is the wrong first instruction for someone who has not made
	// a call yet.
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

// ToolCountFunc reports how many tools this instance exposes. Set by main() —
// internal/api imports this package, so this cannot import it back.
var ToolCountFunc func() int

// ConnectBanner invites someone who has not connected an agent yet to do it.
//
// This is the step the funnel was missing. The landing promises tools for
// agents; you sign up; and you arrive on a home screen of news and markets
// cards with no mention of the thing you came for. The only route onward was
// noticing "Tools" in the sidebar.
//
// Worse, the one thing that did speak to a new arrival was the credits banner,
// which says "Top up to get started" — so the first instruction anyone got
// after signing up was pay, before they had connected anything or seen a single
// call work. That is why this takes priority over that one: you cannot usefully
// spend credits until something is connected.
//
// A missing token is the signal, because a token is the credential you can
// paste. Someone who connected Claude Desktop over OAuth has no token and will
// see this too — it reads as an invitation rather than a claim about them, and
// following it tells them they are already done.
func ConnectBanner(r *http.Request) string {
	_, acc := auth.TrySession(r)
	return connectBannerFor(acc, r.URL.Path)
}

// connected reports whether an account has a credential it could hand an agent.
func connected(acc *auth.Account) bool {
	return acc != nil && len(auth.ListTokens(acc.ID)) > 0
}

func connectBannerFor(acc *auth.Account, path string) string {
	if acc == nil || connected(acc) {
		return ""
	}
	// Not on the pages that answer it.
	switch {
	case strings.HasPrefix(path, "/tools"),
		strings.HasPrefix(path, "/token"),
		strings.HasPrefix(path, "/account/tokens"),
		strings.HasPrefix(path, "/mcp"):
		return ""
	}

	tools := ""
	if ToolCountFunc != nil {
		tools = fmt.Sprintf(" All %d of them, on one server.", ToolCountFunc())
	}
	return `<div class="credits-banner connect-banner">
<strong>Connect your agent.</strong>
<span>This is the app; the tools are the other half.` + tools + `</span>
<a href="/tools">Connect</a>
</div>`
}
