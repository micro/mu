package gateway

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"mu/internal/app"
	"mu/internal/origin"
	"mu/internal/quota"
	"mu/service/apps"
	"mu/x402/payment"
)

const publishName = "apps_publish"

// Paid publishing is only offered on the explicitly configured machine host.
// REST needs verification before its header credential check. MCP checks the
// payment in its resolver, after parsing the call.
func publishRequest(w http.ResponseWriter, r *http.Request, next http.Handler) {
	if !origin.IsX402Host(r) || origin.Self() == "" || !payment.Enabled() || !quota.Metered(quota.OpAppPublish) {
		http.NotFound(w, r)
		return
	}
	if r.Method != "POST" {
		app.MethodNotAllowed(w, r)
		return
	}
	resource := origin.URL(r) + r.URL.Path
	if !payment.HasPayment(r) {
		if !payment.WritePaymentRequired(w, quota.OpAppPublish, resource, nil, "Pay to publish a public HTML app and receive its Micro URL.") {
			app.RespondError(w, 503, "Publishing is unavailable")
		}
		return
	}
	h := &payment.SettleHolder{}
	ctx := context.WithValue(r.Context(), payment.X402ContextKey, true)
	ctx = context.WithValue(ctx, payment.X402SettleKey, h)
	ctx, release := apps.WithPublishPayment(ctx, func() (string, string, error) {
		v := h.Verified
		if v == nil || h.Resp != nil {
			return "", "", errors.New("verified payment required")
		}
		payer := v.Payer()
		if payer == "" {
			return "", "", errors.New("verified payer required")
		}
		receipt, err := v.Settle()
		if err != nil {
			return "", "", err
		}
		h.Resp = receipt
		if receipt.Payer != "" && !strings.EqualFold(receipt.Payer, payer) {
			return "", "", errors.New("payer mismatch")
		}
		return payer, receipt.Transaction, nil
	})
	defer release()
	r = r.WithContext(ctx)
	if r.URL.Path != "/mcp" {
		if _, e := payment.Verify(r, quota.OpAppPublish, resource); e != nil {
			app.RespondError(w, 402, "Payment verification failed")
			return
		}
	}
	w = payment.NewSettleWriter(w, h)
	defer payment.Finish(w)
	next.ServeHTTP(w, r)
}
