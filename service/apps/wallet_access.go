package apps

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"mu/internal/auth"
	"mu/internal/origin"
	"mu/x402/payment"
)

const passOperation = "app_access"

func passName(a *App) string { return fmt.Sprintf("__Host-mu-app-%x", sha256.Sum256([]byte(a.ID))) }
func passSignature(key string, a *App, until string) string {
	mac := hmac.New(sha256.New, []byte(key))
	fmt.Fprintf(mac, "mu-pass-v1\x00%s\x00%s\x00%s\x00%s", a.AuthorID, a.ID, a.Slug, until)
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// A wallet pass grants the app shell and raw document, never a Micro session.
// Only the operator's hourly apps settle to the operator's wallet.
func walletAccess(w http.ResponseWriter, r *http.Request, a *App, settle func(*http.Request, string, string) (*payment.SettleResponse, error)) (allowed, handled bool) {
	key := os.Getenv("MU_APP_PASS_KEY")
	if len(key) < 32 || a.AuthorID != auth.OperatorID || !a.Public || a.Unlisted || a.ID == "" || a.Price < 1 || a.Price > 1000 || a.Cents != 0 || r.Method != "GET" || r.URL.Query().Has("widget") {
		return false, false
	}
	if c, err := r.Cookie(passName(a)); err == nil {
		expiry, sig, ok := strings.Cut(c.Value, ".")
		until, err := strconv.ParseInt(expiry, 10, 64)
		if ok && err == nil && until > time.Now().Unix() && hmac.Equal([]byte(sig), []byte(passSignature(key, a, expiry))) {
			return true, false
		}
	}
	if r.URL.Query().Has("raw") || r.URL.Query().Get("access") != "x402" || !payment.Enabled() {
		return false, false
	}
	base, err := url.Parse(origin.Self())
	if err != nil || base.Scheme != "https" || base.Host == "" || !strings.EqualFold(base.Host, r.Host) {
		http.Error(w, "Use the configured HTTPS app host", 400)
		return false, true
	}
	resource := origin.Self() + "/apps/" + shareSlug(a.Slug) + "?access=x402"
	r = payment.AppPassRequest(r, a.Price)
	if !payment.HasPayment(r) {
		if !payment.WritePaymentRequired(w, passOperation, resource, r, "") {
			http.Error(w, "Wallet access unavailable", 503)
		}
		return false, true
	}
	receipt, err := settle(r, passOperation, resource)
	if err != nil || receipt == nil || !receipt.Success {
		http.Error(w, "Payment not confirmed. Check your wallet before retrying.", http.StatusPaymentRequired)
		return false, true
	}
	raw, _ := json.Marshal(receipt)
	w.Header().Set(payment.HeaderPaymentRespV2, base64.StdEncoding.EncodeToString(raw))
	w.Header().Set(payment.HeaderPaymentRespV1, base64.StdEncoding.EncodeToString(raw))
	until := time.Now().Add(time.Hour)
	expiry := strconv.FormatInt(until.Unix(), 10)
	http.SetCookie(w, &http.Cookie{Name: passName(a), Value: expiry + "." + passSignature(key, a, expiry), Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: 3600, Expires: until})
	return true, false
}
