package market

import (
	"database/sql"
	"time"
)

// SalesActivity is the retained order ledger, not Stripe's cash report.
// Connected creator gross, platform-owned sales and computed application fees
// are deliberately separate. No seller, buyer or purchase details leave here.
type SalesActivity struct {
	ConnectedOrders, PlatformOrders, RevokedOrders               int
	ConnectedGrossCents, PlatformGrossCents, ApplicationFeeCents int64
}

// EconomicSales reports currently paid orders recorded within the given window.
// Revoked (refunded/disputed) orders are counted separately and excluded from
// amounts. Actual fee settlement/payouts, partial refunds and provider fees
// require separate Stripe reconciliation.
func EconomicSales(since, now time.Time) (SalesActivity, error) {
	db, err := open()
	if err != nil {
		return SalesActivity{}, err
	}
	return economicSales(db, since, now)
}

func economicSales(db *sql.DB, since, now time.Time) (SalesActivity, error) {
	var out SalesActivity
	err := db.QueryRow(`SELECT
		count(CASE WHEN status='paid' AND account<>? THEN 1 END),
		count(CASE WHEN status='paid' AND account=? THEN 1 END),
		count(CASE WHEN status='revoked' THEN 1 END),
		coalesce(sum(CASE WHEN status='paid' AND account<>? THEN amount ELSE 0 END),0),
		coalesce(sum(CASE WHEN status='paid' AND account=? THEN amount ELSE 0 END),0),
		coalesce(sum(CASE WHEN status='paid' AND account<>? THEN (amount+5)/10 ELSE 0 END),0)
	FROM orders WHERE paid>=? AND paid<=?`,
		platform, platform, platform, platform, platform, since.Unix(), now.Unix()).Scan(
		&out.ConnectedOrders, &out.PlatformOrders, &out.RevokedOrders,
		&out.ConnectedGrossCents, &out.PlatformGrossCents, &out.ApplicationFeeCents)
	return out, err
}
