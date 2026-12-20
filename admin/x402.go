package admin

import (
	"encoding/csv"
	"fmt"
	"html"
	"math/big"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/settings"
	"mu/internal/usage"
	"mu/x402/payment"
)

func X402Handler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if _, _, err := auth.RequireAdmin(r); err != nil {
		app.Forbidden(w, r, "Admin access required")
		return
	}
	if r.URL.Query().Get("format") == "csv" {
		exportReceipts(w)
		return
	}
	var before int64
	if s := r.URL.Query().Get("before"); s != "" {
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil || n <= 0 {
			http.Error(w, "Invalid page", 400)
			return
		}
		before = n
	}
	var b strings.Builder
	b.WriteString(`<div class="page-stack"><div class="form-actions"><a href="/admin">Admin</a><a href="/admin/config#x402">Config</a><a href="/admin/x402?format=csv">Export settlements (CSV)</a></div>`)
	if before == 0 {
		summary, err := receiptSummary()
		if err != nil {
			http.Error(w, "Unable to load x402 payments", 500)
			return
		}
		events := usage.PaymentActivities()
		b.WriteString(x402Summary(events, summary, time.Now()))
	}
	b.WriteString(`<section class="section-stack"><h2>Settled payments</h2><p class="text-muted">Incoming settlements recorded by Micro (UTC). Direct wallet transfers and payments before receipt recording are not included.</p><div class="table-scroll" tabindex="0" role="region" aria-label="Settled x402 payments"><table class="data-table table-wide"><thead><tr><th>Time (UTC)</th><th>Request / kind</th><th>Received</th><th>Payer</th><th>Details</th></tr></thead><tbody>`)
	count := 0
	var last int64
	err := payment.WalkReceipts(before, 51, func(id int64, r payment.Receipt) error {
		count++
		if count > 50 {
			return nil
		}
		last = id
		writeReceipt(&b, r)
		return nil
	})
	if err != nil {
		http.Error(w, "Unable to load x402 payments", 500)
		return
	}
	if count == 0 {
		b.WriteString(`<tr><td colspan="5">No settlements on this page.</td></tr>`)
	}
	b.WriteString(`</tbody></table></div><div class="form-actions">`)
	if before != 0 {
		b.WriteString(`<a href="/admin/x402">Newest payments</a>`)
	}
	if count > 50 {
		fmt.Fprintf(&b, `<a href="/admin/x402?before=%d">Older payments</a>`, last)
	}
	b.WriteString("</div></section>")
	if before == 0 {
		b.WriteString(`<section class="section-stack"><h2>Recent request stages</h2>`)
		b.WriteString(paymentStageTable(usage.PaymentActivities(), 100))
		b.WriteString(`<p><a href="/admin/activity?surface=x402">More x402 activity</a> · <a href="/admin/log?tab=x402">x402 logs</a></p></section>`)
	}
	b.WriteString("</div>")
	app.Respond(w, r, app.Response{Title: "x402", HTML: b.String()})
}

func receiptAmount(r payment.Receipt) string {
	if r.Symbol == "" || r.Decimals <= 0 || r.Decimals > 30 || r.Atomic == "" {
		return r.Atomic + " atomic units"
	}
	digits := r.Atomic
	if len(digits) <= r.Decimals {
		digits = strings.Repeat("0", 1+r.Decimals-len(digits)) + digits
	}
	i := len(digits) - r.Decimals
	return strings.TrimRight(strings.TrimRight(digits[:i]+"."+digits[i:], "0"), ".") + " " + r.Symbol
}

func writeReceipt(b *strings.Builder, r payment.Receipt) {
	esc := html.EscapeString
	tool := receiptRequest(r)
	fmt.Fprintf(b, `<tr><td>%s</td><td>%s<br><span class="text-muted">%s · %s</span></td><td>%s</td><td class="addr">%s</td><td><details class="disclosure"><summary>Receipt</summary><dl>`, r.Recorded.UTC().Format("Jan 2 15:04:05"), esc(tool), esc(r.Kind), esc(orUnknown(r.Host)), esc(receiptAmount(r)), esc(orUnknown(r.Payer)))
	for _, pair := range [][2]string{{"Path", r.Path}, {"Operation", r.Operation}, {"Recipient", r.Recipient}, {"Network", r.Network}, {"Asset", r.Asset}, {"Reported discovery source", r.DiscoverySource}, {"Reported intermediaries", r.DiscoveryVia}, {"Report via", r.DiscoveryMethod}, {"HTTP referrer", r.ReferrerHost}, {"Bazaar registration", r.BazaarStatus}} {
		fmt.Fprintf(b, "<dt>%s</dt><dd class=\"addr\">%s</dd>", pair[0], esc(orUnknown(pair[1])))
	}
	if len(r.ProviderCosts) > 0 {
		for _, c := range r.ProviderCosts {
			fmt.Fprintf(b, "<dt>%s %s</dt><dd>%d input / %d output tokens · estimated $%.4f</dd>", esc(c.Provider), esc(c.Model), c.InputTokens, c.OutputTokens, c.Cents/100)
		}
	} else {
		b.WriteString("<dt>Provider cost</dt><dd>Not measured</dd>")
	}
	tx := esc(orUnknown(r.Transaction))
	if r.Network == "eip155:8453" && strings.HasPrefix(r.Transaction, "0x") && len(r.Transaction) == 66 {
		tx = `<a rel="noreferrer" href="https://basescan.org/tx/` + esc(url.PathEscape(r.Transaction)) + `">` + tx + `</a>`
	}
	fmt.Fprintf(b, "<dt>Transaction</dt><dd class=\"addr\">%s</dd></dl></details></td></tr>", tx)
}

func receiptRequest(r payment.Receipt) string {
	if r.Tool != "" {
		return r.Tool
	}
	if r.Path != "" && r.Path != "/mcp" {
		return r.Path
	}
	if r.Operation != "" {
		return r.Operation
	}
	return orUnknown(r.Kind)
}

type receiptTotals struct {
	count          int
	amounts        []string
	services       []serviceTotal
	sources        []serviceTotal
	kinds          []serviceTotal
	oldest, newest time.Time
}
type serviceTotal struct {
	name                 string
	count                int
	amounts              []string
	measured             int
	providerCalls        int
	inputTokens          int
	outputTokens         int
	costCents            float64
	measuredRevenueCents float64
}

// Aggregate a bounded recent history, with exact integer arithmetic and no
// conversion across tokens, networks, or currencies.
func receiptSummary() (receiptTotals, error) {
	var result receiptTotals
	type assetKey struct {
		network, asset, symbol string
		decimals               int
	}
	type serviceKey struct {
		name  string
		asset assetKey
	}
	totals := map[assetKey]*big.Int{}
	byService := map[serviceKey]*big.Int{}
	counts := map[string]int{}
	bySource := map[serviceKey]*big.Int{}
	sourceCounts := map[string]int{}
	byKind := map[serviceKey]*big.Int{}
	kindCounts := map[string]int{}
	metrics := map[string]serviceTotal{}
	err := payment.WalkReceipts(0, 1000, func(_ int64, r payment.Receipt) error {
		result.count++
		if result.oldest.IsZero() || r.Recorded.Before(result.oldest) {
			result.oldest = r.Recorded
		}
		if r.Recorded.After(result.newest) {
			result.newest = r.Recorded
		}
		kind := orUnknown(r.Kind)
		kindCounts[kind]++
		name := receiptRequest(r)
		if r.Host != "" {
			name = r.Host + " · " + name
		}
		if r.Kind != "" && r.Kind != "Service" {
			name += " · " + r.Kind
		}
		counts[name]++
		source := discoveryLabel(r.DiscoverySource, r.ReferrerHost)
		sourceCounts[source]++
		n, ok := new(big.Int).SetString(r.Atomic, 10)
		if !ok || n.Sign() < 0 {
			return nil
		}
		key := assetKey{r.Network, r.Asset, r.Symbol, r.Decimals}
		// Calculate contribution only from USDC receipts with measured costs.
		// Never treat an older/uninstrumented request as free.
		if r.Symbol == "USDC" && r.Decimals == 6 && len(r.ProviderCosts) > 0 {
			m := metrics[name]
			m.measured++
			m.providerCalls += len(r.ProviderCosts)
			v, _ := new(big.Float).SetInt(n).Float64()
			m.measuredRevenueCents += v / 10000
			for _, c := range r.ProviderCosts {
				m.costCents += c.Cents
				m.inputTokens += c.InputTokens
				m.outputTokens += c.OutputTokens
			}
			metrics[name] = m
		}
		if totals[key] == nil {
			totals[key] = new(big.Int)
		}
		totals[key].Add(totals[key], n)
		sk := serviceKey{name, key}
		if byService[sk] == nil {
			byService[sk] = new(big.Int)
		}
		byService[sk].Add(byService[sk], n)
		sk = serviceKey{source, key}
		if bySource[sk] == nil {
			bySource[sk] = new(big.Int)
		}
		bySource[sk].Add(bySource[sk], n)
		sk = serviceKey{kind, key}
		if byKind[sk] == nil {
			byKind[sk] = new(big.Int)
		}
		byKind[sk].Add(byKind[sk], n)
		return nil
	})
	format := func(key assetKey, n *big.Int) string {
		label := receiptAmount(payment.Receipt{Network: key.network, Asset: key.asset, Symbol: key.symbol, Decimals: key.decimals, Atomic: n.String()}) + " · " + key.network
		if key.symbol == "" {
			label += " · " + key.asset
		}
		return label
	}
	for key, n := range totals {
		result.amounts = append(result.amounts, format(key, n))
	}
	sort.Strings(result.amounts)
	aggregate := func(counts map[string]int, byKey map[serviceKey]*big.Int) []serviceTotal {
		var lines []serviceTotal
		for name, count := range counts {
			line := serviceTotal{name: name, count: count}
			for key, n := range byKey {
				if key.name == name {
					line.amounts = append(line.amounts, format(key.asset, n))
				}
			}
			sort.Strings(line.amounts)
			lines = append(lines, line)
		}
		sort.Slice(lines, func(i, j int) bool {
			a, b := lines[i], lines[j]
			if a.count != b.count {
				return a.count > b.count
			}
			return a.name < b.name
		})
		return lines
	}
	result.services = aggregate(counts, byService)
	for i := range result.services {
		line := &result.services[i]
		m := metrics[line.name]
		line.measured = m.measured
		line.providerCalls = m.providerCalls
		line.inputTokens = m.inputTokens
		line.outputTokens = m.outputTokens
		line.costCents = m.costCents
		line.measuredRevenueCents = m.measuredRevenueCents
	}
	result.sources = aggregate(sourceCounts, bySource)
	result.kinds = aggregate(kindCounts, byKind)
	return result, err
}

// The referrer is an HTTP hint, not necessarily the original place the client
// discovered the endpoint. Never group it as though the source were verified.
func discoveryLabel(source, referrer string) string {
	if source != "" {
		return source + " (reported)"
	}
	if referrer != "" {
		return referrer + " (HTTP referrer only)"
	}
	return "Unknown"
}

func x402Summary(events []usage.Activity, totals receiptTotals, now time.Time) string {
	var b strings.Builder
	esc := html.EscapeString
	fmt.Fprintf(&b, `<section class="section-stack"><p><strong>%s</strong> · %s · receiving address <span class="addr">%s</span></p>`, esc(orUnknown(settings.Get("X402_HOST"))), esc(payment.Network()), esc(orUnknown(settings.Get("X402_PAY_TO"))))
	counts := map[string]int{}
	for _, a := range events {
		if a.At.Before(now.Add(-24 * time.Hour)) {
			continue
		}
		counts[a.Outcome]++
	}
	b.WriteString(`<h2>Last 24 hours</h2><div class="traffic-stats">`)
	usage.Stat(&b, "Challenges", counts["challenge"])
	usage.Stat(&b, "Verified", counts["verified"])
	usage.Stat(&b, "Settlement events", counts["ok"])
	usage.Stat(&b, "Rejected / failed", counts["verification rejected"]+counts["settlement unconfirmed"]+counts["work failed; not charged"])
	b.WriteString(`</div><p class="text-muted">Recent stages, not unique requests. Up to 5,000 x402 events over 14 days. Verified is not paid. An unconfirmed settlement needs reconciliation before retrying. Discovery sources, intermediaries and HTTP referrers are unverified caller reports. Bazaar registration is catalogue feedback, not evidence that a buyer came from Agentic Market.</p>`)
	fmt.Fprintf(&b, `<h2>Recorded receipts</h2><p><strong>%d settlements</strong> (latest 1,000 at most)</p>`, totals.count)
	for _, a := range totals.amounts {
		fmt.Fprintf(&b, `<p class="addr">%s</p>`, esc(a))
	}
	if len(totals.services) > 0 {
		b.WriteString(`<div class="table-scroll" tabindex="0" role="region" aria-label="Receipts by request"><table class="data-table"><thead><tr><th>Request / operation</th><th>Settlements</th><th>Received</th><th>Measured provider usage</th><th>Estimated contribution</th></tr></thead><tbody>`)
		for _, service := range totals.services {
			fmt.Fprintf(&b, `<tr><td>%s</td><td>%d</td><td class="addr">%s</td>`, esc(service.name), service.count, esc(strings.Join(service.amounts, "; ")))
			if service.measured > 0 && service.measuredRevenueCents > 0 {
				fmt.Fprintf(&b, "<td>%d calls · %d/%d receipts<br>%d input / %d output tokens<br>Estimated $%.4f</td><td>$%.4f (%.1f%%)</td>", service.providerCalls, service.measured, service.count, service.inputTokens, service.outputTokens, service.costCents/100, (service.measuredRevenueCents-service.costCents)/100, 100*(service.measuredRevenueCents-service.costCents)/service.measuredRevenueCents)
			} else {
				b.WriteString("<td>Not measured</td><td>—</td>")
			}
			b.WriteString("</tr>")
		}
		b.WriteString(`</tbody></table></div><p class="text-muted">Estimated contribution covers only settled USDC receipts with measured text, routing, Places or Brave provider usage. Excludes infrastructure, unmeasured providers, failed/unsettled requests and any credits or discounts; it is not actual profit. <a href="/admin/traffic#spend">All provider spend</a></p>`)
	}
	if len(totals.sources) > 0 {
		b.WriteString(`<h2>Receipts by discovery source</h2><p class="text-muted">Reported original sources take precedence over HTTP referrers; neither proves attribution.</p><div class="table-scroll" tabindex="0" role="region" aria-label="Receipts by discovery source"><table class="data-table"><thead><tr><th>Discovery source</th><th>Settlements</th><th>Received</th></tr></thead><tbody>`)
		for _, source := range totals.sources {
			fmt.Fprintf(&b, `<tr><td>%s</td><td>%d</td><td class="addr">%s</td></tr>`, esc(source.name), source.count, esc(strings.Join(source.amounts, "; ")))
		}
		b.WriteString(`</tbody></table></div>`)
	}
	b.WriteString(`</section>`)
	return b.String()
}

// Same bounded event projection for the admin dashboard and the x402 logs tab.
func paymentStageTable(events []usage.Activity, limit int) string {
	var b strings.Builder
	esc := html.EscapeString
	b.WriteString(`<p class="text-muted">Discovery source, intermediaries, HTTP referrer and user agent are caller-supplied; missing does not identify a client. Inputs, signed payments and full referrer URLs are not stored.</p><div class="table-scroll" tabindex="0" role="region" aria-label="x402 request stages"><table class="data-table table-wide"><thead><tr><th>Time (UTC)</th><th>Request</th><th>Stage</th><th>Price</th><th>Discovery source</th><th>Details</th></tr></thead><tbody>`)
	for i, a := range events {
		if i >= limit {
			break
		}
		stage := a.Outcome
		if a.Surface == "payment" && a.Outcome == "ok" {
			stage = "settled"
		}
		price := a.Price
		if price == "" && a.AmountAtomic != "" {
			price = a.AmountAtomic + " atomic units · " + a.Asset
		}
		tool := receiptRequest(payment.Receipt{Tool: a.Tool, Path: a.Path, Operation: a.Operation})
		fmt.Fprintf(&b, `<tr><td>%s</td><td>%s<br><span class="text-muted">%s</span></td><td>%s</td><td>%s</td><td>%s</td><td><details class="disclosure"><summary>Details</summary><dl>`, a.At.UTC().Format("Jan 2 15:04:05"), esc(tool), esc(a.Host), esc(stage), esc(orUnknown(price)), esc(discoveryLabel(a.DiscoverySource, a.ReferrerHost)))
		for _, pair := range [][2]string{{"Path", a.Path}, {"Payer", a.Account}, {"Network", a.Network}, {"Asset", a.Asset}, {"Transaction", a.Transaction}, {"Bazaar registration", a.BazaarStatus}, {"Reported discovery source", a.DiscoverySource}, {"Reported intermediaries", a.DiscoveryVia}, {"Report via", a.DiscoveryMethod}, {"HTTP referrer", a.ReferrerHost}, {"User agent", a.UserAgent}} {
			fmt.Fprintf(&b, `<dt>%s</dt><dd class="addr">%s</dd>`, pair[0], esc(orUnknown(pair[1])))
		}
		b.WriteString(`</dl></details></td></tr>`)
	}
	if len(events) == 0 {
		b.WriteString(`<tr><td colspan="6">No x402 events recorded yet.</td></tr>`)
	}
	b.WriteString(`</tbody></table></div>`)
	fmt.Fprintf(&b, `<p class="text-muted">Showing up to %d recent stages.</p>`, limit)
	return b.String()
}

func orUnknown(s string) string {
	if s == "" {
		return "unavailable"
	}
	return s
}

func receiptFields(r payment.Receipt) []string {
	fields := []string{r.Recorded.UTC().Format(time.RFC3339Nano), "settled", r.Kind, r.Host, r.Path, r.Operation, r.Network, r.Transaction, r.Payer, r.Recipient, r.Asset, r.Symbol, r.Atomic, receiptAmount(r), r.Tool, r.ReferrerHost, r.BazaarStatus, r.DiscoverySource, r.DiscoveryVia, r.DiscoveryMethod}
	for i, s := range fields {
		if t := strings.TrimSpace(s); t != "" && strings.ContainsAny(t[:1], "=+-@") {
			fields[i] = "'" + s
		}
	}
	return fields
}

func exportReceipts(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="x402-payments.csv"`)
	out := csv.NewWriter(w)
	out.Write(strings.Split("recorded_utc,status,kind,host,path,operation,network,transaction,payer,recipient,asset,symbol,amount_atomic,display_amount,tool,reported_referrer,bazaar_status,discovery_source,discovery_via,discovery_method", ","))
	var before int64
	for {
		var batch [][]string
		err := payment.WalkReceipts(before, 500, func(id int64, r payment.Receipt) error {
			before = id
			batch = append(batch, receiptFields(r))
			return nil
		})
		if err != nil {
			app.Log("x402", "receipt export failed: %v", err)
			panic(http.ErrAbortHandler)
		}
		if err := out.WriteAll(batch); err != nil {
			return
		}
		if len(batch) < 500 {
			return
		}
	}
}
