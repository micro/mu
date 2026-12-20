package billing

import (
	"testing"
	"time"

	"mu/internal/quota"
)

func TestEconomicLedgerClassification(t *testing.T) {
	now := time.Date(2026, 12, 20, 13, 0, 0, 0, time.UTC)
	start := time.Date(2026, 11, 21, 0, 0, 0, 0, time.UTC)
	tx := func(kind, op string, n int, meta map[string]any) *Transaction {
		return &Transaction{Type: kind, Operation: op, Amount: n, CreatedAt: start, Metadata: meta}
	}
	plan := func(tier string, until time.Time) *Transaction {
		return tx(txAllowance, "subscription", 0, map[string]any{
			"tier": tier, "invoice": tier, "monthly_credits": 1000,
			"period_start": start.Unix(), "period_end": until.Unix(),
		})
	}
	history := map[string][]*Transaction{
		"a": {
			plan("starter", now.Add(time.Hour)),
			tx(TxTopup, quota.OpTopup, 500, map[string]any{"source": "stripe", "amount": 500}),
			tx(TxTopup, quota.OpTopup, 100, map[string]any{"source": "stripe"}),
			tx(TxTopup, "topup_usdc", 300, map[string]any{"source": "usdc"}),
			tx(TxTopup, "admin_grant", 50, nil),
			tx(TxTopup, OpWelcome, 25, nil),
			tx(TxTopup, "historic", 40, nil),
			tx(TxSpend, quota.OpAgentRun, -10, map[string]any{"monthly_credits": 30, "daily_credits": 2, "signup_credits": 3}),
			tx(TxRefund, quota.OpAgentRun, 5, map[string]any{"monthly_credits": 7}),
			tx(TxSpend, quota.OpAgentRun, -100, map[string]any{"pending": true}),
			tx(TxRefund, quota.OpMailSend, 8, nil), // refund of a previous window's debit
			tx(TxSpend, quota.OpAppUse, -89, nil),
			tx(TxTransfer, quota.OpTransfer, -100, nil),
			tx(TxSpend, quota.OpEscrowHold, -100, nil),
			tx(TxSpend, "old_operation", -6, nil),
			tx(TxSpend, quota.OpAgentRun, 0, nil),
		},
		"group:b": {
			plan("pro", now.Add(time.Hour)),
			tx(TxTopup, quota.OpAppRevenue, 89, nil),
			tx(TxTopup, quota.OpAgentRevenue, 99, map[string]any{"source": "mu_pay"}),
			tx(TxSpend, quota.OpAgentRun, 0, map[string]any{"monthly_credits": 5}),
			tx(TxTransfer, quota.OpTransfer, 100, nil),
		},
		"expired":    {plan("pro", now)},
		includedPool: {tx(TxSpend, quota.OpAgentRun, 0, map[string]any{"daily_credits": 1000})},
	}
	before := tx(TxTopup, quota.OpTopup, 900, map[string]any{"source": "stripe", "amount": 900})
	before.CreatedAt = start.Add(-time.Nanosecond)
	future := tx(TxSpend, quota.OpMailSend, -70, nil)
	future.CreatedAt = now.Add(time.Second)
	history["a"] = append(history["a"], before, future, nil)
	got := summarizeEconomics(now, history, map[string]*Credits{
		"a": {Balance: 321}, "group:b": {Balance: 123}, includedPool: {Balance: 110}, "nil": nil,
	}, map[string]bool{quota.OpAgentRun: true, quota.OpMailSend: true})
	if !got.Since.Equal(start) || !got.AsOf.Equal(now) || got.StarterPeriods != 1 || got.ProPeriods != 1 || got.PrepaidBalance != 444 {
		t.Fatalf("incorrect periods, cutoff or balance: %+v", got)
	}
	if got.StripeTopupCents != 500 || got.StripeTopupCredits != 600 || got.StripeWithoutAmount != 1 || got.USDCTopupCredits != 300 ||
		got.GrantCredits != 75 || got.OtherTopupCredits != 40 || got.AppCreatorCredits != 89 || got.AgentCreatorCredits != 99 {
		t.Fatalf("cash, grant or creator credit misclassified: %+v", got)
	}
	if got.PendingReservations != 1 || got.ServiceUse != (CreditUse{Prepaid: -3, Monthly: 28, Legacy: 5}) ||
		got.OtherUse != (CreditUse{Prepaid: 6}) || got.ByOperation[quota.OpAgentRun] != (CreditUse{Prepaid: 5, Monthly: 28, Legacy: 5}) ||
		got.ByOperation[quota.OpMailSend] != (CreditUse{Prepaid: -8}) || len(got.ByOperation) != 2 {
		t.Fatalf("service usage, transfers, pending, or refund not correct: %+v", got)
	}
	// Pure read: no pending flags changed and no entries added or removed.
	if history["a"][9].Metadata["pending"] != true || history["a"][7].Amount != -10 || len(history["a"]) != 19 {
		t.Fatal("economic report mutated ledger")
	}
}
