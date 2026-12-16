package admin

import (
	"encoding/csv"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"mu/internal/app"
	"mu/internal/auth"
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
	b.WriteString(`<div class="page-stack"><p><a href="/admin">Admin</a> · <a href="/admin/x402?format=csv">Download all settlements (CSV)</a></p><p>Incoming x402 payments recorded by this instance. Times are UTC. Direct wallet transfers are excluded.</p>`)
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
		b.WriteString("<p>No settlements on this page.</p>")
	}
	if before != 0 {
		b.WriteString(`<a href="/admin/x402">Newest payments</a>`)
	}
	if count > 50 {
		fmt.Fprintf(&b, `<a href="/admin/x402?before=%d">Older payments</a>`, last)
	}
	b.WriteString("</div>")
	app.Respond(w, r, app.Response{Title: "x402 payments", HTML: b.String()})
}

func receiptAmount(r payment.Receipt) string {
	if r.Symbol == "" || r.Decimals <= 0 || r.Atomic == "" {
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
	fmt.Fprintf(b, `<section class="record-card" style="overflow-wrap:anywhere"><h2>%s · %s</h2><p>%s · Settled · %s</p>`, esc(receiptAmount(r)), esc(r.Operation), r.Recorded.UTC().Format("2006-01-02 15:04:05"), esc(r.Kind))
	if r.Host != "" || r.Path != "" {
		fmt.Fprintf(b, "<p>%s</p>", esc(r.Host+r.Path))
	}
	fmt.Fprintf(b, "<p>From %s<br>To %s</p><p>Network %s<br>Asset %s</p>", esc(orUnknown(r.Payer)), esc(r.Recipient), esc(r.Network), esc(r.Asset))
	tx := esc(orUnknown(r.Transaction))
	if r.Network == "eip155:8453" && strings.HasPrefix(r.Transaction, "0x") && len(r.Transaction) == 66 {
		tx = `<a rel="noreferrer" href="https://basescan.org/tx/` + esc(url.PathEscape(r.Transaction)) + `">` + tx + `</a>`
	}
	fmt.Fprintf(b, "<p>Transaction %s</p></section>", tx)
}

func orUnknown(s string) string {
	if s == "" {
		return "unavailable"
	}
	return s
}

func receiptFields(r payment.Receipt) []string {
	fields := []string{r.Recorded.UTC().Format(time.RFC3339Nano), "settled", r.Kind, r.Host, r.Path, r.Operation, r.Network, r.Transaction, r.Payer, r.Recipient, r.Asset, r.Symbol, r.Atomic, receiptAmount(r)}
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
	out.Write(strings.Split("recorded_utc,status,kind,host,path,operation,network,transaction,payer,recipient,asset,symbol,amount_atomic,display_amount", ","))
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
