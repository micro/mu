package admin

// The operator's answer to "what is this instance doing?".
//
// Two directions of one question, and they were two nav entries. Requests is
// what people and agents ask of it, over time and broken down by endpoint,
// tool, caller and surface. Spend is what that costs us in third-party APIs.
// An operator seeing a spike wants both at once — the traffic that caused it
// and the bill it is running up — and had to open two pages to get them.
//
// One overview with the selected request window and provider costs in the
// same view. The detailed x402 ledger belongs to /admin/x402.
//
// The chart is a server-rendered SVG. A page of bars needs no library, no CDN
// (the CSP would refuse one anyway) and no client-side fetching, and it is the
// same data whether the operator is on a laptop or a phone.

import (
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strings"
	"time"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/usage"
)

// TrafficHandler shows what this instance is being asked to do.
//
// The chart, tabs, stats and tables come from internal/usage — the caller's own
// /usage page draws the same picture from the same helpers, so the operator's
// view and a user's view can be read against each other.
func TrafficHandler(w http.ResponseWriter, r *http.Request) {
	_, _, err := auth.RequireAdmin(r)
	if err != nil {
		app.Forbidden(w, r, "Admin access required")
		return
	}

	if r.URL.Query().Get("tab") == "spend" {
		// Keep existing bookmarks and links to the old separate spend tab.
		http.Redirect(w, r, "/admin/traffic#spend", http.StatusSeeOther)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	var sb strings.Builder
	sb.WriteString(`<div class="page-stack">`)
	window := r.URL.Query().Get("window")
	if window == "" {
		window = "day"
	}
	win := usage.WindowFor(window)
	who := strings.TrimSpace(r.URL.Query().Get("caller"))
	var keep url.Values
	if who != "" {
		keep = url.Values{"caller": {who}}
	}

	sb.WriteString(`<section class="section-stack"><h2>Requests</h2>`)
	sb.WriteString(usage.TabsWith("/admin/traffic", win, keep))
	sb.WriteString(`<div class="traffic-stats">`)
	usage.Stat(&sb, "Calls ("+strings.ToLower(win.Label)+")", usage.TotalOver(win.Res, win.Points))
	usage.Stat(&sb, "Model calls", usage.ModelsOver(win.Res, win.Points))
	providerSince, days := app.DailyCosts()
	today := time.Now().UTC().Format("2006-01-02")
	var cost float64
	recorded := false
	for _, day := range days {
		if day.Day == today {
			cost, recorded = day.CostCents, true
			break
		}
	}
	label := "—"
	if recorded {
		label = fmt.Sprintf("$%.4f", cost/100)
	}
	fmt.Fprintf(&sb, `<div class="traffic-stat"><span class="traffic-stat-n">%s</span><span class="traffic-stat-l">Estimated provider cost today (UTC)</span></div>`, label)
	sb.WriteString(`</div><p><a href="#economics">Economics</a> · <a href="/admin/x402">x402 requests and receipts</a></p>`)
	sb.WriteString(usage.ChartSVG(usage.Series(win.Res, win.Points), win))
	sb.WriteString(`<p class="text-muted text-sm">Calls and HTTP responses are separate counters; 2xx does not establish application success. Cost is a provider estimate, not an invoice.</p></section>`)

	// Breakdowns over the same window.
	sb.WriteString(`<div class="traffic-grid">`)
	usage.Table(&sb, "Endpoints and tools", usage.Top(win.Res, win.Points, usage.ByName, 20))

	// Each caller links to their own breakdown, in the window being looked at
	// — a drill-down that silently changed the window would answer a different
	// question from the one the row was showing.
	usage.LinkTable(&sb, "Callers", usage.Top(win.Res, win.Points, usage.ByUser, 20), who,
		func(key string) string {
			if key == usage.Other {
				return "" // the tail past the cap, not a caller
			}
			q := url.Values{"caller": {key}}
			if win.Slug != "" {
				q.Set("window", win.Slug)
			}
			return "/admin/traffic?" + q.Encode()
		})

	usage.Table(&sb, "Surface", usage.Top(win.Res, win.Points, usage.BySurface, 10))
	usage.Table(&sb, "HTTP responses", usage.Top(win.Res, win.Points, usage.ByOutcome, 20))
	sb.WriteString(`</div>`)

	// The drill-down below the grid, not inside it.
	//
	// It was a fourth cell in a three-up auto-fit grid, so opening a caller
	// reflowed the other three into different columns — the page rearranged
	// itself around the thing you had just clicked, which reads as the click
	// having broken something.
	if who != "" {
		rows, rest := usage.TopFor(win.Res, win.Points, who, 20)
		sb.WriteString(`<div class="traffic-drill">`)
		usage.TableWithRest(&sb, who+" is calling", rows, rest)
		sb.WriteString(`<p class="text-sm"><a href="/admin/traffic?window=` +
			html.EscapeString(win.Slug) + `">All callers</a></p>`)
		sb.WriteString(`</div>`)
	}

	duration := map[string]time.Duration{"live": 2 * time.Hour, "day": 24 * time.Hour, "week": 7 * 24 * time.Hour, "quarter": 90 * 24 * time.Hour}[win.Slug]
	sb.WriteString(`<details class="disclosure"><summary>Host breakdown (recent records)</summary>`)
	sb.WriteString(hostUsageCard(usage.Activities(false), time.Now().Add(-duration), who))
	sb.WriteString(`</details><p class="text-sm text-muted">Minutes are kept for 2 hours, hours for 7 days, days for 90. Request activity retains metadata only.</p>`)
	sb.WriteString(economicsCard(time.Now(), providerSince, days))
	sb.WriteString(`<section id="spend" class="section-stack"><h2>Provider spend</h2><p class="text-muted">Daily estimates and attributed model usage, independent of the request window above.</p><div class="table-scroll" tabindex="0" role="region" aria-label="Daily provider estimates"><table class="data-table"><thead><tr><th>UTC day</th><th>Calls</th><th>Estimated cost</th></tr></thead><tbody>`)
	for i, d := range days {
		if i == 7 {
			break
		}
		fmt.Fprintf(&sb, `<tr><td>%s</td><td>%d</td><td>$%.4f</td></tr>`, html.EscapeString(d.Day), d.Calls, d.CostCents/100)
	}
	if len(days) == 0 {
		sb.WriteString(`<tr><td colspan="3">No provider estimates recorded.</td></tr>`)
	}
	sb.WriteString(`</tbody></table></div><details class="disclosure"><summary>Full cost breakdown and recent provider calls</summary>`)
	sb.WriteString(spendCard())
	sb.WriteString(`</details><details class="disclosure"><summary>Agent run health</summary>`)
	sb.WriteString(agentHealthCard())
	sb.WriteString(`</details></section></div>`)

	app.Respond(w, r, app.Response{Title: "Usage",
		Description: "What this instance is being asked to do", HTML: sb.String()})
}

// SpendMoved retains the old address and takes the operator directly to costs.
func SpendMoved(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/admin/traffic#spend", http.StatusSeeOther)
}
