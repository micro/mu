package billing

import (
	"sync"
	"sync/atomic"
	"testing"
)

func TestAppItemReceipts(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const buyer, author = "item-buyer-test", "item-seller-test"
	defer DeleteCredits(buyer)
	defer DeleteCredits(author)
	if err := AddCredits(buyer, 20, "fixture", nil); err != nil {
		t.Fatal(err)
	}
	buy := func(item, req string, confirm bool) (bool, error) {
		return ChargeAppItem(buyer, author, "reader", "app", item, req, 5, confirm)
	}
	if _, err := buy("river", "", false); err == nil {
		t.Fatal("opened before payment")
	}
	var fresh atomic.Int32
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			first, err := buy("river", "", true)
			if err != nil {
				t.Error(err)
			}
			if first {
				fresh.Add(1)
			}
		})
	}
	wg.Wait()
	if fresh.Load() != 1 || Balance(buyer) != 15 || Balance(author) != 5 {
		t.Fatal("duplicate charge")
	}
	if _, err := ChargeAppUse(buyer, author, "reader", "app", 5, false); err == nil {
		t.Fatal("item granted hourly pass")
	}
	if _, err := buy("next", "", false); err == nil {
		t.Fatal("another article unlocked")
	}
	for _, req := range []string{"job1", "job1", "job2"} {
		if _, err := buy("report", req, true); err != nil {
			t.Fatal(err)
		}
	}
	if Balance(buyer) != 5 || Balance(author) != 15 {
		t.Fatal("retry charged twice")
	}
	if _, err := ChargeAppUse(buyer, author, "reader", "app", 5, true); err != nil {
		t.Fatal(err)
	}
	if _, err := buy("third", "", true); err == nil {
		t.Fatal("insufficient balance or hour granted item")
	}
	if _, err := buy("river", "", false); err != nil {
		t.Fatal("paid item lost", err)
	}
}
