package server

import (
	"encoding/json"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/files"
	"mu/internal/market"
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
	const free = `<section class="plan-section section-stack"><h2>What’s free?</h2>
<p>Try free <a href="/apps?pricing=free">apps</a> and <a href="/?view=kids">Kids activities</a> without an account. Sign up to pin apps to Home, personalise your Feed, keep notes and manage your calendar.</p></section>`
	if !billing.PaymentsEnabled() {
		b.WriteString(app.Column() + `<h1>Pricing</h1>` + free + `<p>No usage charges on this self-hosted instance. <a href="/studio">Create an app in Studio</a>.</p></div>`)
		app.Respond(w, r, app.Response{Title: "Pricing", HTML: b.String()})
		return
	}
	description := "Start with a free personal workspace. Add credits for AI assistance, paid tools and app creation, or choose a monthly plan for regular use and personalised updates."
	b.WriteString(`<div class="public-app-hub">` + app.Column() + `<section class="guest-welcome pricing-intro"><h1>Pay for the AI you use</h1><p>` + description + `</p></section>`)
	messageCost := quota.OperationCost(quota.OpAgentRun)
	_, _, sessionErr := auth.RequireSession(r)
	buildCost := quota.OperationCost(quota.OpAppBuild)
	editCost := quota.OperationCost(quota.OpAppEdit)
	b.WriteString(`<div class="card-grid comparison-grid" aria-label="Compare plans"><section class="card plan-card"><h2>Pay as you go</h2><p class="plan-price"><strong>1¢ / credit</strong></p><p>For occasional help from Micro, paid tools and creating apps.</p><ul class="plan-benefits"><li>Add credit whenever you need it.</li><li>Purchased credits do not expire.</li><li>Scheduled briefs require a monthly plan.</li></ul><p class="text-sm text-muted">1 credit = 1 US cent.</p><div class="form-actions">`)
	if billing.TopUpConfigured() {
		if sessionErr == nil {
			b.WriteString(`<a class="btn" href="/account/topup">Top up</a>`)
		} else {
			b.WriteString(`<a class="btn" href="/signup?redirect=%2Faccount%2Ftopup">Get started</a>`)
		}
	}
	b.WriteString(`</div></section>` + billing.MonthlyPricingHTML(r) + `</div><p class="text-muted">Monthly plans renew automatically; cancel any time. Choose which scheduled updates to enable.</p>`)
	b.WriteString(free)
	if billing.AppPlansAvailable() {
		b.WriteString(`<section class="plan-section section-stack"><h2>One plan across your devices</h2><p>Starter and Pro include unlimited access to <a href="/apps?pricing=included">public paid apps by Micro</a>. Sign in with your account on each device. For a household, subscribe in <a href="/groups">Groups</a> and invite each person with their own account. Everyone gets the apps and keeps their own data.</p><p>App access lasts through the paid period, even if your credits run out. AI, paid tools, in-app purchases and independent creators’ apps are separate.</p></section>`)
	}
	b.WriteString(`<section class="plan-section section-stack"><h2>What do credits buy?</h2>
 <p>Use credits to ask Micro for help, build apps in <a href="/studio">Studio</a> or use paid features inside an app.</p>
 <ul><li>One assistant reply without paid tools costs <strong>` + strconv.Itoa(messageCost) + ` credits</strong>.</li>
 <li>Generating a new app costs <strong>` + strconv.Itoa(buildCost) + ` credits</strong>. Each AI edit costs <strong>` + strconv.Itoa(editCost) + ` credits</strong>.</li></ul>
 <p>Ask Micro for five meal ideas in one reply without paid tools for <strong>` + strconv.Itoa(messageCost) + ` credits</strong>. In an app, you might pay once to unlock an article or pay per request to generate a report. Micro asks before charging. Reopening the article or retrying the same request ID is free.</p><p>In Studio, building a spelling game and asking Studio for two changes costs <strong>` + strconv.Itoa(buildCost+2*editCost) + ` credits</strong> (` + strconv.Itoa(buildCost+2*editCost) + `¢ at the top-up rate). Playing it in the browser uses no credits unless you use a paid feature.</p></section>`)
	b.WriteString(`<section class="plan-section section-stack"><h2>Share an assistant</h2><p>Create a group for shared conversations, agents and events. Invite people without adding subscriptions for each member. Each group has its own prepaid balance or Starter or Pro plan, with a shared credit allowance and spending limit.</p><p><a href="/groups">Create a group</a></p></section>`)
	if billing.CryptoConfigured() {
		b.WriteString(`<p><a class="btn" href="/account/topup#crypto">Pay with crypto</a></p><p>Buy credits directly from your wallet with USDC on Base. 1 USDC = 100 credits.</p>`)
	}
	b.WriteString(`<section id="costs" class="plan-section section-stack"><h2>Additional costs and limits</h2><p>Paid tools such as web searches and directions add to the cost of a reply. You can keep using free features when your credits run out.</p><details class="disclosure"><summary>Usage details and limits</summary><p>You can also use services directly. Keeping notes and documents, managing your calendar, storing files and browsing published news, videos and market prices do not use credits.</p><p>Files includes ` + strconv.Itoa(files.MaxOwnerBytes/(1<<20)) + ` MiB per account, up to ` + strconv.Itoa(files.MaxBytes/(1<<20)) + ` MiB per file. The same file limits apply on every plan.</p><p><a href="/services">Explore services</a></p>` + billing.PricingTableHTML() + `</details></section>`)
	b.WriteString(`<section class="plan-section section-stack"><h2>How can I charge for my app?</h2><p>Keep the app free to open and charge credits per request or per article. For timed access, offer a one-hour pass instead. You keep all credits to spend on Micro. They cannot be withdrawn.</p></section>
<section class="plan-section section-stack"><h2>Who pays when I share an app?</h2><p>Publish your own HTML for free with a Micro account, directly or through a connected assistant. Sharing a free app leaves your credits and personal data private. If someone uses a paid service in your app, they sign in and use their own credits.</p><p>Choose Unlisted to share a free app with anyone who has its link, or Public to list it in the app directory. Unlisted links can be forwarded.</p></section>`)
	if market.PlatformEnabled() {
		b.WriteString(`<section class="plan-section section-stack"><h2>Buy an app once</h2><p>Selected Micro apps have a one-time price in US dollars. Pay by card and reopen them from Apps in Studio. AI features may use additional credits.</p></section>`)
	}
	if market.Enabled() {
		b.WriteString(`<section class="plan-section section-stack"><h2>Sell an app</h2><p>Set a one-time price in <a href="/studio?view=sales&amp;tab=payments">Studio Payments</a>. Buyers pay in US dollars. On a $4.99 sale, Micro keeps $0.50. Stripe deducts processing fees from your remaining $4.49. <a href="/studio?view=sales&amp;tab=payments">Set up Stripe payouts</a> to start selling.</p><p>App purchases are separate from credits and monthly plans. AI features can cost extra.</p></section>`)
	}
	b.WriteString(`<section class="plan-section section-stack"><h2>Tools for agents</h2><p>Use Micro’s services from your own agent through MCP or the API, with the same service rates and account balance.</p><p><a href="/tools">Browse tools</a> · <a href="/x402">Pay per call with USDC</a></p></section></div></div>`)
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
