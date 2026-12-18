package app

import (
	"context"
	"testing"
)

func TestRequestCostsIsolation(t *testing.T) {
	a := WithRequestCosts(context.Background())
	b := WithRequestCosts(context.Background())
	RecordRequestCost(a, ProviderCost{Provider: "provider", Cents: 3.5})
	RecordRequestCost(b, ProviderCost{Provider: "another", Cents: 0.5})
	RecordRequestCost(context.Background(), ProviderCost{Provider: "unmeasured"})
	got := RequestCosts(a).Snapshot()
	if len(got) != 1 || got[0].Cents != 3.5 {
		t.Fatal(got)
	}
	got[0].Cents = 999
	if RequestCosts(a).Snapshot()[0].Cents != 3.5 || RequestCosts(b).Snapshot()[0].Cents != 0.5 {
		t.Fatal("meter mixed requests")
	}
}
