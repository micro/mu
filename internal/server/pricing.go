package server

import (
	"encoding/json"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/files"
	"mu/internal/quota"
	"mu/x402/billing"
	"net/http"
	"strconv"
	"strings"
)

func PricingHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Add("Vary", "Accept")
	if app.WantsJSON(r) {
		pricingHandlerJSON(w, r)
		return
	}
	if hostedWorkspace(r) && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
		if _, acc := auth.TrySession(r); acc != nil {
			http.Redirect(w, r, "/account#subscription", http.StatusSeeOther)
			return
		}
	}
	var b strings.Builder
	b.WriteString(app.Column())
	b.WriteString(`<section class="plan-section section-stack"><h2>Build with <a href="/studio">Micro Studio</a></h2><p>Open free public apps without an account. Sign in to create your own apps and choose who can use them.</p>`)
	if billing.PaymentsEnabled() {
		cost := strconv.Itoa(quota.OperationCost(quota.OpAppBuild))
		b.WriteString(`<p>Generating an app costs <strong>` + cost + ` credits</strong> (` + cost + `¢ at the pay-as-you-go rate). You can use your monthly credits or top up. Connected services may cost extra.</p>`)
	}
	b.WriteString(`</section>`)

	description := "Use Micro’s apps, assistant and everyday tools. Choose a monthly plan or pay as you go."
	if !billing.PaymentsEnabled() {
		b.WriteString(`<p>No usage charges on this self-hosted instance.</p></div>`)
		app.Respond(w, r, app.Response{Title: "Pricing", HTML: b.String()})
		return
	}
	messageCost := quota.OperationCost(quota.OpAgentRun)
	_, _, sessionErr := auth.RequireSession(r)
	b.WriteString(`<div class="card-grid comparison-grid" aria-label="Compare plans"><section class="card plan-card"><h2>Pay as you go</h2><p class="plan-price"><strong>1¢ / credit</strong></p><p>Assistant replies and paid tools, without a subscription.</p><ul class="plan-benefits"><li>Add credit whenever you need it.</li><li>Purchased credits do not expire.</li><li>Scheduled briefs require a monthly plan.</li></ul><p class="text-sm text-muted">1 credit = 1 US cent.</p><div class="form-actions">`)
	if billing.TopUpConfigured() {
		if sessionErr == nil {
			b.WriteString(`<a class="btn" href="/account/topup">Top up</a>`)
		} else {
			b.WriteString(`<a class="btn" href="/signup?redirect=%2Faccount%2Ftopup">Get started</a>`)
		}
	}
	b.WriteString(`</div></section>` + billing.MonthlyPricingHTML(r) + `</div><p class="text-muted">Monthly plans renew automatically; cancel any time. Choose which scheduled updates to enable.</p>`)
	b.WriteString(`<section class="plan-section section-stack"><h2>Apps for you and your family</h2><p>Free public apps and free apps shared by link can be opened without an account. Activities that run entirely in the browser do not use assistant credits. Online features may require the person using the app to sign in; paid assistant and service operations use their available balance.</p><p>Sharing an app does not share your account, conversations or credit balance. It also does not automatically share the app’s saved data: some apps save on each device, while others use an account.</p><p>Choose Unlisted to share a free app with anyone who has its link, or Public to list it in the app directory. Unlisted links can be forwarded.</p></section>`)
	b.WriteString(`<section class="plan-section section-stack"><h2>Share an assistant</h2><p>Create a group for shared conversations, agents and events. Invite people without adding subscriptions for each member. Each group has its own prepaid balance or Starter or Pro plan, with a shared credit allowance and spending limit.</p><p><a href="/groups">Create a group</a></p></section>`)
	if billing.CryptoConfigured() {
		b.WriteString(`<p><a class="btn" href="/account/topup#crypto">Pay with crypto</a></p><p>Buy credits directly from your wallet with USDC on Base. 1 USDC = 100 credits.</p>`)
	}
	b.WriteString(`<section id="costs" class="plan-section section-stack"><h2>What uses credits?</h2><p>Credits pay for assistant replies and chargeable service operations, whether you use them through an app, directly or through Micro. A reply without paid tools costs ` + strconv.Itoa(messageCost) + ` credits. Paid operations, such as web searches, directions, sending messages and generating apps, are added to that cost.</p><p>A task can use several operations, so its total depends on what Micro needs to do. Included services remain available when you run out of credits; chargeable operations need an available allowance or balance.</p><details class="disclosure"><summary>Usage details and limits</summary><p>You can also use services directly. Keeping notes and documents, managing your calendar, storing files and browsing published news, videos and market prices do not use credits.</p><p>Files includes ` + strconv.Itoa(files.MaxOwnerBytes/(1<<20)) + ` MiB per account, up to ` + strconv.Itoa(files.MaxBytes/(1<<20)) + ` MiB per file. The same file limits apply on every plan.</p><p><a href="/services">Explore services</a></p>` + billing.PricingTableHTML() + `</details></section>`)
	b.WriteString(`<section class="plan-section section-stack"><h2>Tools for agents</h2><p>Use Micro’s services from your own agent through MCP or the API, with the same service rates and account balance.</p><p><a href="/tools">Browse tools</a></p></section></div>`)
	app.Respond(w, r, app.Response{Title: "Pricing", Description: description, HTML: b.String()})
}

func pricingHandlerJSON(w http.ResponseWriter, r *http.Request) {
	type limit struct {
		Label string `json:"label"`
		Limit int    `json:"limit"`
	}
	limits := []limit{}
	for _, p := range quota.Prices() {
		if n := quota.DailyLimit(p.Op); n != quota.NoLimit {
			limits = append(limits, limit{p.Label, n})
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "private, no-store")
	plans := []billing.Plan{}
	for _, tier := range []string{"starter", "pro"} {
		if p, ok := billing.SubscriptionPlan(tier); ok {
			plans = append(plans, p)
		}
	}
	json.NewEncoder(w).Encode(map[string]any{
		"plans":    plans,
		"payments": billing.PaymentsEnabled(), "topup": billing.TopUpConfigured(),
		"question_cost": quota.OperationCost(quota.OpAgentRun), "welcome": billing.SignupCredits,
		"monthly": func() any {
			p, ok := billing.MonthlyPlan()
			if ok {
				return p
			}
			return nil
		}(),
		"daily": quota.DailyCredits(), "prices": billing.Pricing(), "limits": limits,
	})
}
