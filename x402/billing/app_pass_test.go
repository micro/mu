package billing

import (
	"sync"
	"testing"
)

func TestCreditPass(t *testing.T) {
	const buyer = "pass-buyer"
	const owner = "pass-owner"
	defer DeleteCredits(buyer)
	defer DeleteCredits(owner)
	if err := AddCredits(buyer, 100, "test", nil); err != nil {
		t.Fatal(err)
	}
	start := Balance(owner)
	if _, err := ChargeAppUse(buyer, owner, "demo", "stable", 10, false); err == nil {
		t.Fatal("no pass")
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if _, err := ChargeAppUse(buyer, owner, "demo", "stable", 10, true); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if Balance(owner) != start+10 {
		t.Fatal("duplicate charge")
	}
	if _, err := ChargeAppUse(buyer, owner, "renamed", "stable", 10, false); err != nil {
		t.Fatal(err)
	}
	if _, err := ChargeAppUse(buyer, owner, "demo", "different", 10, false); err == nil {
		t.Fatal("different app")
	}
}
