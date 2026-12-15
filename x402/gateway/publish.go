package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"mu/internal/api"
	"mu/internal/app"
	"mu/internal/origin"
	"mu/internal/quota"
	"mu/service/apps"
	"mu/x402/payment"
)

const publishName = "apps_publish"

type publishKey struct{}

func registerPublish() {
	if !payment.Enabled() || api.HasTool(publishName) {
		return
	}
	api.RegisterToolOpen(api.Tool{Name: publishName, WalletOp: quota.OpAppPublish, Method: "POST",
		Description: "Publish self-contained HTML as a public web app on Micro. Pay once via x402, no account required. Returns a public URL. With a Micro account use apps_create for free instead. Only publish content you have permission to share.",
		Params:      []api.ToolParam{{Name: "name", Type: "string", Required: true, Description: "Public app name"}, {Name: "html", Type: "string", Required: true, Description: "Complete self-contained HTML up to 256 KiB"}, {Name: "description", Type: "string", Description: "Short description"}}}, publishApp)
}

func publishApp(ctx context.Context, args map[string]any) (string, error) {
	holder, _ := ctx.Value(publishKey{}).(*payment.SettleHolder)
	if holder == nil || holder.Verified == nil || holder.Resp != nil {
		return "", errors.New("publish through the x402 host with a wallet payment")
	}
	name, _ := args["name"].(string)
	description, _ := args["description"].(string)
	doc, _ := args["html"].(string)
	slug, e := apps.PublishWalletApp(name, description, doc, func() (string, string, error) {
		v := holder.Verified
		payer := v.Payer()
		if payer == "" {
			return "", "", errors.New("verified payer required")
		}
		receipt, err := v.Settle()
		if err != nil {
			return "", "", err
		}
		holder.Resp = receipt
		if receipt.Payer != "" && !strings.EqualFold(receipt.Payer, payer) {
			return "", "", errors.New("payer mismatch")
		}
		return payer, receipt.Transaction, nil
	})
	if e != nil {
		return "", e
	}
	b, e := json.Marshal(map[string]string{"slug": slug, "url": origin.Self() + "/apps/" + slug})
	return string(b), e
}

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
	r = r.WithContext(context.WithValue(ctx, publishKey{}, h))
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
