package usage

import (
	"strings"
	"time"
)

// Activity contains operational metadata only, never arguments, bodies or secrets.
type Activity struct {
	Tool            string    `json:"tool,omitempty"`
	DiscoverySource string    `json:"discovery_source,omitempty"`
	DiscoveryVia    string    `json:"discovery_via,omitempty"`
	DiscoveryMethod string    `json:"discovery_method,omitempty"`
	ReferrerHost    string    `json:"referrer_host,omitempty"`
	BazaarStatus    string    `json:"bazaar_status,omitempty"`
	Price           string    `json:"price,omitempty"`
	PaymentMethod   string    `json:"payment_method,omitempty"`
	AmountAtomic    string    `json:"amount_atomic,omitempty"`
	Asset           string    `json:"asset,omitempty"`
	Network         string    `json:"network,omitempty"`
	Transaction     string    `json:"transaction,omitempty"`
	At              time.Time `json:"at"`
	Surface         string    `json:"surface"`
	Operation       string    `json:"operation"`
	Account         string    `json:"account"`
	Host            string    `json:"host,omitempty"`
	IP              string    `json:"ip,omitempty"`
	UserAgent       string    `json:"user_agent,omitempty"`
	Path            string    `json:"path,omitempty"`
	TokenID         string    `json:"token_id,omitempty"`
	Outcome         string    `json:"outcome"`
	Status          int       `json:"status,omitempty"`
	DurationMS      int64     `json:"duration_ms,omitempty"`
}

const maxActivity = 5000
const maxFailures = 2000
const maxPaymentActivity = 5000

func RecordActivity(a Activity) {
	if a.At.IsZero() {
		a.At = now().UTC()
	}
	if a.Account == "" {
		a.Account = "guest"
	}
	if len(a.Operation) > 160 {
		a.Operation = a.Operation[:160]
	}
	if len(a.UserAgent) > 512 {
		a.UserAgent = a.UserAgent[:512]
	}
	if len(a.Path) > 2048 {
		a.Path = a.Path[:2048]
	}
	if len(a.Tool) > 160 {
		a.Tool = a.Tool[:160]
	}
	if len(a.ReferrerHost) > 255 {
		a.ReferrerHost = a.ReferrerHost[:255]
	}
	if len(a.DiscoverySource) > 253 {
		a.DiscoverySource = a.DiscoverySource[:253]
	}
	if len(a.DiscoveryVia) > 1024 {
		a.DiscoveryVia = a.DiscoveryVia[:1024]
	}
	if len(a.DiscoveryMethod) > 32 {
		a.DiscoveryMethod = a.DiscoveryMethod[:32]
	}
	if len(a.Price) > 512 {
		a.Price = a.Price[:512]
	}
	if len(a.Host) > 255 {
		a.Host = a.Host[:255]
	}
	if len(a.IP) > 64 {
		a.IP = a.IP[:64]
	}
	mu.Lock()
	defer mu.Unlock()
	if rings.PaymentActivity == nil {
		rings.PaymentActivity = historicalPayments(rings.Activity)
	}
	rings.Activity = append(rings.Activity, a)
	if len(rings.Activity) > maxActivity {
		rings.Activity = rings.Activity[len(rings.Activity)-maxActivity:]
	}
	if a.PaymentMethod == "x402" && (a.Surface == "x402" || a.Surface == "payment") {

		rings.PaymentActivity = append(rings.PaymentActivity, a)
		if len(rings.PaymentActivity) > maxPaymentActivity {
			rings.PaymentActivity = rings.PaymentActivity[len(rings.PaymentActivity)-maxPaymentActivity:]
		}
	}
	if !routineNotFound(a) && a.Outcome != "ok" && a.Outcome != "created" && a.Outcome != "revoked" && a.Outcome != "challenge" && a.Outcome != "verified" {
		rings.Failures = append(rings.Failures, a)
		if len(rings.Failures) > maxFailures {
			rings.Failures = rings.Failures[len(rings.Failures)-maxFailures:]
		}
	}
	dirty = true
}
func Activities(failures bool) []Activity {
	mu.Lock()
	defer mu.Unlock()
	src := rings.Activity
	if failures {
		src = rings.Failures
	}
	out := []Activity{}
	cutoff := now().AddDate(0, 0, -14)
	for i := len(src) - 1; i >= 0; i-- {
		if src[i].At.After(cutoff) && (!failures || !routineNotFound(src[i])) {
			out = append(out, src[i])
		}
	}
	return out
}

func historicalPayments(src []Activity) []Activity {
	out := []Activity{}
	for _, a := range src {
		if a.PaymentMethod == "x402" && (a.Surface == "x402" || a.Surface == "payment") {
			out = append(out, a)
		}
	}
	if len(out) > maxPaymentActivity {
		out = out[len(out)-maxPaymentActivity:]
	}
	return out
}

// PaymentActivities returns recent x402 stages independently of the busy general
// activity ring. Settlements are also retained separately in the payment ledger.
func PaymentActivities() []Activity {
	mu.Lock()
	defer mu.Unlock()
	out := []Activity{}
	cutoff := now().AddDate(0, 0, -14)
	src := rings.PaymentActivity
	if src == nil {
		// Older stores only have the shared ring.
		src = rings.Activity
	}
	for i := len(src) - 1; i >= 0; i-- {
		a := src[i]
		if a.PaymentMethod == "x402" && (a.Surface == "x402" || a.Surface == "payment") && a.At.After(cutoff) {
			out = append(out, a)
		}
	}
	return out
}

// Classify a failure without retaining potentially sensitive error text.
func FailureKind(status int, message string) string {
	s := strings.ToLower(message)
	switch {
	case strings.Contains(s, "credit"), strings.Contains(s, "balance"), strings.Contains(s, "quota"), status == 402:
		return "credits or quota"
	case strings.Contains(s, "timeout"), strings.Contains(s, "deadline"), status == 408, status == 504:
		return "timeout"
	case status == 429, strings.Contains(s, "rate limit"):
		return "rate limited"
	case status == 404:
		return "not found"
	case status == 400:
		return "invalid request"
	case status == 405:
		return "method not allowed"
	case status == 401:
		return "authentication refused"
	case status == 403, strings.Contains(s, "forbidden"), strings.Contains(s, "permission"), strings.Contains(s, "blocked"), strings.Contains(s, "authorization"):
		return "access blocked"
	case status >= 500:
		return "service failure"
	default:
		return "request failed"
	}
}

// Anonymous missing-page requests remain in Activity, not the actionable feed.
// This does not infer bot activity or hide signed-in users' broken links.
func routineNotFound(a Activity) bool {
	return a.Surface == "http" && a.Status == 404 && (a.Account == "" || a.Account == "guest")
}
