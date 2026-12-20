package market

import (
	"path/filepath"
	"testing"
	"time"
)

func TestEconomicSalesSeparatesCreatorAndPlatform(t *testing.T) {
	db, err := database(filepath.Join(t.TempDir(), "market.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Date(2026, 12, 20, 14, 0, 0, 0, time.UTC)
	since := now.AddDate(0, 0, -29)
	for _, order := range []struct {
		id, account, status string
		cents               int
		paid                any
	}{
		{"creator-1", "acct_a", "paid", 499, since.Unix()},
		{"creator-2", "acct_b", "paid", 105, now.Unix()},
		{"platform-1", platform, "paid", 1000, now.Unix()},
		{"revoked", "acct_a", "revoked", 100, now.Unix()},
		{"pending", "acct_a", "pending", 999, nil},
		{"old", "acct_a", "paid", 777, since.Add(-time.Second).Unix()},
		{"future", platform, "paid", 777, now.Add(time.Second).Unix()},
	} {
		_, err := db.Exec(`INSERT INTO orders(id,app,owner,buyer,title,snapshot,account,amount,status,created,paid)
			VALUES(?,?,?,?,?,?,?,?,?,?,?)`, order.id, order.id, "owner", "buyer", "private", "private", order.account,
			order.cents, order.status, since.Unix(), order.paid)
		if err != nil {
			t.Fatal(err)
		}
	}
	got, err := economicSales(db, since, now)
	want := SalesActivity{ConnectedOrders: 2, PlatformOrders: 1, RevokedOrders: 1, ConnectedGrossCents: 604, PlatformGrossCents: 1000, ApplicationFeeCents: 61}
	if err != nil || got != want {
		t.Fatalf("got %+v, err=%v, want %+v", got, err, want)
	}
}
