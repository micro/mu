package markets

import (
	"fmt"
	"strings"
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
