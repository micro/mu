package payment

import (
	"net/http"
	"net/url"
	"strings"

	"mu/internal/origin"
	"mu/internal/usage"
)

// Request metadata deliberately excludes inputs (including query parameters),
// signed payment headers, and raw referrer URLs. A reported referring host is
// a hint from the caller, never verified marketplace or buyer attribution.
func requestActivity(r *http.Request, operation string) usage.Activity {
	host := r.Host
	if u, err := url.Parse(origin.URL(r)); err == nil && u.Host != "" {
		host = u.Host
	}
	tool, _ := r.Context().Value(mcpToolKey{}).(string)
	if tool == "" && strings.HasPrefix(r.URL.Path, "/api/v1/") {
		tool = strings.ReplaceAll(strings.TrimPrefix(r.URL.Path, "/api/v1/"), "/", "_")
	}
	referrer := ""
	if u, err := url.Parse(r.Referer()); err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.User == nil {
		referrer = discoveryHost(u.Hostname())
	}
	if len(tool) > 160 {
		tool = tool[:160]
	}
	if len(referrer) > 255 {
		referrer = referrer[:255]
	}
	a := usage.Activity{Surface: "x402", PaymentMethod: "x402", Host: host, Path: r.URL.Path,
		Operation: operation, Tool: tool, ReferrerHost: referrer, UserAgent: r.UserAgent()}
	headerAttribution(r, &a)
	return a
}

func (v *Verified) paymentActivity() usage.Activity {
	a := v.activity
	a.Surface, a.PaymentMethod = "x402", "x402"
	a.Host, a.Path, a.Operation = v.host, v.path, v.operation
	if a.Account == "" {
		a.Account = v.Payer()
	}
	return a
}

// RecordUncharged records a verified request whose work failed before any
// attempt to settle. It does not alter payment state or retry settlement.
func (v *Verified) RecordUncharged(status int) {
	if v.settlementAttempted.Load() {
		return
	}
	recordStage(v.paymentActivity(), "work failed; not charged", []PaymentRequirements{*v.req}, status)
}

// Price labels are exact decimal token amounts; unknown tokens keep the atomic
// unit and asset identity. A challenge can advertise more than one option.
func priceLabel(req PaymentRequirements) string {
	digits := req.AmountAtomic()
	for _, a := range x402AssetsByNetwork[NormalizeNetwork(req.Network)] {
		if strings.EqualFold(a.Address, req.Asset) {
			if len(digits) <= a.Decimals {
				digits = strings.Repeat("0", a.Decimals-len(digits)+1) + digits
			}
			i := len(digits) - a.Decimals
			decimal := strings.TrimRight(strings.TrimRight(digits[:i]+"."+digits[i:], "0"), ".")
			return decimal + " " + a.Symbol
		}
	}
	return digits + " atomic units (" + req.Asset + ")"
}

func recordStage(a usage.Activity, outcome string, reqs []PaymentRequirements, status int) {
	a.Surface, a.PaymentMethod, a.Outcome, a.Status = "x402", "x402", outcome, status
	var quotes []string
	for _, req := range reqs {
		quotes = append(quotes, priceLabel(req))
	}
	a.Price = strings.Join(quotes, " or ")
	if len(reqs) == 1 {
		a.AmountAtomic, a.Asset, a.Network = reqs[0].AmountAtomic(), reqs[0].Asset, reqs[0].Network
	}
	usage.RecordActivity(a)
}
