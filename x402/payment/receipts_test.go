package payment

import "testing"

func TestReceiptHistory(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	req := &PaymentRequirements{Network: "base", PayTo: "old", Amount: "10001", Asset: x402AssetsByNetwork["eip155:8453"]["USDC"].Address}
	RecordSettlement(req, Receipt{Transaction: "0xAbc", Payer: "buyer"})
	req.PayTo = "new"
	req.Network = "eip155:8453"
	RecordSettlement(req, Receipt{Transaction: "0xabc"})
	RecordSettlement(req, Receipt{Transaction: "0xdef", Kind: "Credit top-up"})
	var cursor int64
	var all []Receipt
	for {
		n := len(all)
		err := WalkReceipts(cursor, 1, func(id int64, r Receipt) error { cursor = id; all = append(all, r); return nil })
		if err != nil {
			t.Fatal(err)
		}
		if len(all) == n {
			break
		}
	}
	if len(all) != 2 || all[0].Recipient != "new" || all[1].Recipient != "old" || all[1].Atomic != "10001" || all[1].Symbol != "USDC" || all[1].Payer != "buyer" || all[1].Recorded.IsZero() {
		t.Fatal(all)
	}
}
