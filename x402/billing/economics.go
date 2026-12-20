package billing

import (
	"time"

	"mu/internal/quota"
)

// EconomicActivity is a read-only view of the retained instance ledger. Credits
// are product units, not recognized revenue. In particular a transfer, grant,
// consumption of an allowance or creator credit must never count as cash.
type EconomicActivity struct {
	Since, AsOf                            time.Time
	StarterPeriods, ProPeriods             int
	PrepaidBalance                         int64
	StripeTopupCredits, StripeTopupCents   int64
	StripeWithoutAmount                    int
	USDCTopupCredits                       int64
	GrantCredits, OtherTopupCredits        int64
	AppCreatorCredits, AgentCreatorCredits int64
	ServiceUse                             CreditUse
	OtherUse                               CreditUse
	ByOperation                            map[string]CreditUse
	PendingReservations                    int
}

// CreditUse distinguishes prepaid credit from monthly and legacy allowances.
// Net amounts use the date each debit/refund was recorded, so a refund of a
// previous period's debit can be negative within the selected window.
type CreditUse struct {
	Prepaid, Monthly, Legacy int64
}

func (u *CreditUse) add(v CreditUse) {
	u.Prepaid += v.Prepaid
	u.Monthly += v.Monthly
	u.Legacy += v.Legacy
}

func (u CreditUse) Total() int64 { return u.Prepaid + u.Monthly + u.Legacy }

// Economics reports the current and preceding 29 UTC days from existing
// records. It does not write to the ledger, fetch invoices, or call providers.
func Economics(now time.Time) EconomicActivity {
	operations := make(map[string]bool)
	for _, p := range quota.Prices() {
		operations[p.Op] = true
	}
	return withLedger(func(_ *ledger) EconomicActivity {
		return summarizeEconomics(now, transactions, balances, operations)
	})
}

func summarizeEconomics(now time.Time, history map[string][]*Transaction, wallets map[string]*Credits, operations map[string]bool) EconomicActivity {
	now = now.UTC()
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, -29)
	out := EconomicActivity{Since: start, AsOf: now, ByOperation: make(map[string]CreditUse)}
	for id, balance := range wallets {
		if id != includedPool && balance != nil {
			out.PrepaidBalance += int64(balance.Balance)
		}
	}
	for id, list := range history {
		// The pool contains anonymized legacy daily usage of deleted owners,
		// not a customer, wallet or service debit.
		if id == includedPool {
			continue
		}
		if plan := monthlyForTransactions(list, now); plan.Credits > 0 {
			switch plan.Tier {
			case "starter":
				out.StarterPeriods++
			case "pro":
				out.ProPeriods++
			}
		}
		for _, tx := range list {
			if tx == nil || tx.CreatedAt.Before(start) || tx.CreatedAt.After(now) {
				continue
			}
			switch tx.Type {
			case TxTopup:
				if tx.Amount <= 0 {
					continue
				}
				n := int64(tx.Amount)
				switch {
				case isWelcome(tx) || tx.Operation == "admin_grant":
					out.GrantCredits += n
				case tx.Operation == quota.OpAppRevenue:
					out.AppCreatorCredits += n
				case tx.Operation == quota.OpAgentRevenue:
					out.AgentCreatorCredits += n
				case tx.Operation == quota.OpTopup && tx.Metadata["source"] == "stripe":
					out.StripeTopupCredits += n
					if amount := metadataInt(tx.Metadata["amount"]); amount > 0 {
						out.StripeTopupCents += int64(amount)
					} else {
						out.StripeWithoutAmount++
					}
				case tx.Operation == "topup_usdc" && tx.Metadata["source"] == "usdc":
					out.USDCTopupCredits += n
				default:
					// Old/unknown credits cannot be inferred to be purchases.
					out.OtherTopupCredits += n
				}
			case TxSpend, TxRefund:
				if tx.Type == TxSpend && tx.Metadata["pending"] == true {
					out.PendingReservations++
					continue
				}
				// Transfers between owners and creator unlocks are not
				// consumed service credits; the creator credit above is the
				// single view of unlocks, not additional platform income.
				switch tx.Operation {
				case quota.OpAppUse, quota.OpTransfer, quota.OpEscrowHold, quota.OpEscrowRelease, quota.OpEscrowRefund:
					continue
				}
				sign := int64(1)
				if tx.Type == TxRefund {
					sign = -1
				}
				use := CreditUse{
					Prepaid: -int64(tx.Amount),
					Monthly: sign * int64(metadataInt(tx.Metadata["monthly_credits"])),
					Legacy:  sign * (int64(metadataInt(tx.Metadata["daily_credits"])) + int64(metadataInt(tx.Metadata["signup_credits"]))),
				}
				if use == (CreditUse{}) {
					continue
				}
				if !operations[tx.Operation] {
					out.OtherUse.add(use)
					continue
				}
				out.ServiceUse.add(use)
				previous := out.ByOperation[tx.Operation]
				previous.add(use)
				out.ByOperation[tx.Operation] = previous
			}
		}
	}
	return out
}
