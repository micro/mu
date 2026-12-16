package admin

import (
	"mu/x402/payment"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestReceiptOutput(t *testing.T) {
	for _, path := range []string{"/admin/x402", "/admin/x402?format=csv"} {
		w := httptest.NewRecorder()
		X402Handler(w, httptest.NewRequest("GET", path, nil))
		if w.Code == 200 || strings.Contains(w.Body.String(), "amount_atomic") {
			t.Fatal(w.Code)
		}
	}
	r := payment.Receipt{Operation: "<script>", Host: "=1+2", Atomic: "123", Symbol: "USDC", Decimals: 6}
	var b strings.Builder
	writeReceipt(&b, r)
	if strings.Contains(b.String(), "<script>") || !strings.Contains(b.String(), "0.000123 USDC") || receiptFields(r)[3] != "'=1+2" {
		t.Fatal(b.String())
	}
}
