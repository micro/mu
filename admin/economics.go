package admin

import (
	"fmt"
	"html"
	"sort"
	"strings"
	"time"

	"mu/internal/app"
	"mu/internal/market"
	"mu/x402/billing"
)

// economicsCard joins aggregates, never balances with receipts: USDC-funded
// credits and the corresponding settlement may describe the very same payment.
func economicsCard(now time.Time, providerSince time.Time, days []app.DailyCost) string {
	activity := billing.Economics(now)
	receipts, err := receiptSummary()
	sales, salesErr := market.EconomicSales(activity.Since, activity.AsOf)
	return renderEconomics(activity, providerSince, days, receipts, err, sales, salesErr)
}

func renderEconomics(a billing.EconomicActivity, providerSince time.Time, days []app.DailyCost, receipts receiptTotals, receiptErr error, sales market.SalesActivity, salesErr error) string {
	var b strings.Builder
	esc := html.EscapeString
	fmt.Fprintf(&b, `<section id="economics" class="section-stack"><h2>Economics</h2><p class="text-muted">Retained ledger records from %s through %s UTC (30 calendar days including today). Paid periods and prepaid balances are current. Credits are not cash revenue.</p>`, a.Since.Format("2 Jan 2006"), a.AsOf.Format("2 Jan 2006"))
	b.WriteString(`<div class="table-scroll" tabindex="0" role="region" aria-label="Economic activity"><table class="data-table"><thead><tr><th>Measure</th><th>Recorded value</th></tr></thead><tbody>`)
	row := func(label, value string) {
		fmt.Fprintf(&b, "<tr><td>%s</td><td>%s</td></tr>", esc(label), esc(value))
	}
	credits := func(n int64) string { return fmt.Sprintf("%d credits", n) }
	row("Current paid workspace periods (including groups)", fmt.Sprintf("%d Starter · %d Pro", a.StarterPeriods, a.ProPeriods))
	// The ledger knows the paid service period, not the cash actually collected
	// or the current subscription status in Stripe.
	if a.StripeTopupCredits == 0 {
		row("Stripe top-ups", "No recorded purchases")
	} else if a.StripeTopupCents == 0 {
		row("Stripe top-ups", credits(a.StripeTopupCredits)+" issued · gross amount unavailable")
	} else {
		row("Stripe top-ups", fmt.Sprintf("%s issued · $%d.%02d recorded gross (known amounts only)", credits(a.StripeTopupCredits), a.StripeTopupCents/100, a.StripeTopupCents%100))
	}
	if a.StripeWithoutAmount > 0 {
		row("Stripe top-ups without recorded amount", fmt.Sprint(a.StripeWithoutAmount))
	}
	row("USDC top-ups (credits issued)", credits(a.USDCTopupCredits))
	row("Service usage, net of recorded refunds", fmt.Sprintf("%d prepaid · %d monthly · %d legacy credits", a.ServiceUse.Prepaid, a.ServiceUse.Monthly, a.ServiceUse.Legacy))
	row("Creator app unlock credits", credits(a.AppCreatorCredits))
	row("Micro Pay creator credits", credits(a.AgentCreatorCredits))
	if salesErr != nil {
		row("Cash app sales", "Order data unavailable")
	} else if sales.PlatformOrders+sales.ConnectedOrders+sales.RevokedOrders == 0 {
		row("Cash app sales", "No recorded paid or revoked orders")
	} else {
		money := func(cents int64) string { return fmt.Sprintf("$%d.%02d", cents/100, cents%100) }
		row("Platform app sales (gross)", fmt.Sprintf("%s · %d orders", money(sales.PlatformGrossCents), sales.PlatformOrders))
		row("Connected creator app sales (gross)", fmt.Sprintf("%s · %d orders", money(sales.ConnectedGrossCents), sales.ConnectedOrders))
		row("Computed app commissions (not fee settlements)", money(sales.ApplicationFeeCents))
		if sales.RevokedOrders > 0 {
			row("Revoked orders (excluded from amounts)", fmt.Sprint(sales.RevokedOrders))
		}
	}
	row("Operator and welcome grants", credits(a.GrantCredits))
	row("Unclassified credit additions", credits(a.OtherTopupCredits))
	row("Other net ledger debits (not classified as service usage)", credits(a.OtherUse.Total()))
	row("Current prepaid balances (includes grants and creator credits)", credits(a.PrepaidBalance))
	if a.PendingReservations > 0 {
		row("Pending reservations (excluded from usage)", fmt.Sprint(a.PendingReservations))
	}
	var cost float64
	var calls, recordedDays int
	for _, day := range days {
		if day.Day >= a.Since.Format("2006-01-02") && day.Day <= a.AsOf.Format("2006-01-02") {
			cost += day.CostCents
			calls += day.Calls
			recordedDays++
		}
	}
	if recordedDays == 0 {
		row("Estimated provider cost", "No estimates recorded for this window")
	} else {
		row("Estimated provider cost", fmt.Sprintf("$%.4f · %d records across %d days", cost/100, calls, recordedDays))
	}
	b.WriteString(`</tbody></table></div><p class="text-sm text-muted">Paid periods reflect recorded allowances, even if exhausted or set to cancel. Cash app sales use currently paid orders recorded during the window; computed commissions are not reconciled Stripe fees. Deleted owners and older unrecorded activity are absent from the ledger. Net usage uses the date of each debit or refund; a refund may relate to an earlier window.</p>`)
	if !providerSince.IsZero() {
		fmt.Fprintf(&b, `<p class="text-sm text-muted">Provider estimates collected since %s UTC. Missing records are not zero cost. <a href="#spend">Provider breakdown</a></p>`, providerSince.UTC().Format("2 Jan 2006 15:04"))
	}
	b.WriteString(`<details class="disclosure"><summary>Service credit use by operation</summary><div class="table-scroll" tabindex="0" role="region" aria-label="Net service credit use"><table class="data-table"><thead><tr><th>Operation</th><th>Prepaid</th><th>Monthly</th><th>Legacy</th><th>Net credits</th></tr></thead><tbody>`)
	names := make([]string, 0, len(a.ByOperation))
	for name := range a.ByOperation {
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool {
		x, y := a.ByOperation[names[i]].Total(), a.ByOperation[names[j]].Total()
		if x != y {
			return x > y
		}
		return names[i] < names[j]
	})
	for _, name := range names {
		use := a.ByOperation[name]
		fmt.Fprintf(&b, "<tr><td>%s</td><td>%d</td><td>%d</td><td>%d</td><td>%d</td></tr>", esc(name), use.Prepaid, use.Monthly, use.Legacy, use.Total())
	}
	if len(names) == 0 {
		b.WriteString(`<tr><td colspan="5">No net service credit activity recorded.</td></tr>`)
	}
	b.WriteString(`</tbody></table></div></details><h3>x402 receipts</h3>`)
	switch {
	case receiptErr != nil:
		b.WriteString(`<p>Receipt data unavailable.</p>`)
	case receipts.count == 0:
		b.WriteString(`<p>No recorded x402 settlements.</p>`)
	default:
		fmt.Fprintf(&b, `<p>%d latest recorded settlements (at most 1,000, independent of the 30-day window). %s to %s UTC.</p>`, receipts.count, receipts.oldest.UTC().Format("2 Jan 2006"), receipts.newest.UTC().Format("2 Jan 2006"))
		b.WriteString(`<div class="table-scroll" tabindex="0" role="region" aria-label="x402 receipts by kind"><table class="data-table"><thead><tr><th>Kind</th><th>Settlements</th><th>Received</th></tr></thead><tbody>`)
		for _, kind := range receipts.kinds {
			amounts := strings.Join(kind.amounts, "; ")
			if amounts == "" {
				amounts = "Amount unavailable"
			}
			fmt.Fprintf(&b, "<tr><td>%s</td><td>%d</td><td>%s</td></tr>", esc(kind.name), kind.count, esc(amounts))
		}
		b.WriteString(`</tbody></table></div>`)
	}
	b.WriteString(`<p class="text-sm text-muted">Credit top-up receipts may also appear as credit issuance above. Do not add these measures. Amounts are separated by asset and network. <a href="/admin/x402">Settlement details</a></p><p class="text-sm text-muted">Not measured here: subscription cash receipts or MRR, sponsorship, creator cash payouts, actual infrastructure bills, provider invoices, refunds outside the ledger, taxes and payment fees. These records are not a profit and loss statement.</p></section>`)
	return b.String()
}
