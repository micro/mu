package markets

import (
	"fmt"
	"html"
	"math"
	"mu/internal/app"
	"strings"
	"time"
)

func FeedSymbols() map[string]string {
	out := make(map[string]string, len(tickers)+len(futuresKeys))
	for _, group := range [][]string{tickers, futuresKeys} {
		for _, symbol := range group {
			out[symbol] = symbol
		}
	}
	return out
}

func PersonalPrices(symbols []string) string {
	prices, available := AllPrices(), FeedSymbols()
	var b strings.Builder
	b.WriteString(`<table class="w-full" aria-label="Selected market prices">`)
	shown := 0
	for _, symbol := range symbols {
		price, found := prices[symbol]
		if _, allowed := available[symbol]; !allowed || !found {
			continue
		}
		fmt.Fprintf(&b, `<tr><th scope="row" class="cell">%s</th><td class="cell-right">$%.2f</td></tr>`, symbol, price)
		shown++
	}
	if shown == 0 {
		return `<p class="text-muted">No prices available for your selected symbols.</p>`
	}
	return b.String() + `</table>`
}

// PublicPreview reads only cached, available quotes and labels each quote's age.
// A missing quote is not zero, and showing an old quote without a timestamp
// would make a start page misleading.
func PublicPreview() string {
	return publicPreview(AllPriceData())
}

func publicPreview(prices map[string]PriceData) string {
	var rows strings.Builder
	for _, symbol := range []string{"BTC", "ETH", "OIL", "GOLD"} {
		p, ok := prices[symbol]
		if !ok || p.Price <= 0 || math.IsNaN(p.Price) || math.IsInf(p.Price, 0) {
			continue
		}
		age := "Time unavailable"
		if !p.UpdatedAt.IsZero() {
			age = app.TimeAgo(p.UpdatedAt)
			if time.Since(p.UpdatedAt) > 4*refreshEvery {
				age += " (stale)"
			}
		}
		fmt.Fprintf(&rows, `<tr><th scope="row" class="cell">%s</th><td class="cell-right">$%.2f</td><td class="cell-right text-muted">%s</td></tr>`, symbol, p.Price, html.EscapeString(age))
	}
	if rows.Len() == 0 {
		return ""
	}
	return `<p class="text-muted text-sm">Cached prices (USD)</p><table class="w-full" aria-label="Cached market prices in US dollars">` + rows.String() + `</table>`
}
