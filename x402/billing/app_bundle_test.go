package billing

import (
	"testing"
	"time"

	"mu/internal/group"
)

func TestBundleFollowsPaidPeriodsAndMembership(t *testing.T) {
	acc := subscriptionFixture(t)
	now := time.Now()
	g, err := group.Create(acc.ID, "Home", false)
	if err != nil {
		t.Fatal(err)
	}
	defer group.Change(g.ID, acc.ID, "delete", "", "")
	const member = "bundle-household-member"
	if err := group.Change(g.ID, acc.ID, "invite", member, ""); err != nil {
		t.Fatal(err)
	}
	if err := grantMonthly(acc.ID, "sub_first", "in_old_bundle", 10, now.Add(-2*time.Hour).Unix(), now.Add(-time.Hour).Unix()); err != nil {
		t.Fatal(err)
	}
	if AppBundle(acc.ID) {
		t.Fatal("expired period")
	}
	if err := grantMonthly(acc.ID, "sub_first", "in_bundle", 10, now.Add(-time.Hour).Unix(), now.Add(time.Hour).Unix(), "starter"); err != nil {
		t.Fatal(err)
	}
	settle, err := reserveIncluded(acc.ID, "bundle-test", 10)
	if err != nil {
		t.Fatal(err)
	}
	if err := settle(true); err != nil {
		t.Fatal(err)
	}
	if Monthly(acc.ID).Remaining != 0 || !AppBundle(acc.ID) {
		t.Fatal("spending the last credit must not terminate app access")
	}
	if err := group.Change(g.ID, member, "accept", "", ""); err != nil {
		t.Fatal(err)
	}
	if AppBundle(member) {
		t.Fatal("personal subscription shared through group")
	}
	if err := grantMonthly(group.Scope(g.ID), "sub_group", "in_"+g.ID, 20, now.Add(-time.Hour).Unix(), now.Add(time.Hour).Unix()); err != nil {
		t.Fatal(err)
	}
	if !AppBundle(member) || AppBundle("") || AppBundle(group.Scope(g.ID)) {
		t.Fatal("group access must require an individual member")
	}
	if err := group.Change(g.ID, acc.ID, "remove", member, ""); err != nil {
		t.Fatal(err)
	}
	if AppBundle(member) {
		t.Fatal("former member retained access")
	}
	if err := group.Change(g.ID, acc.ID, "invite", member, ""); err != nil || AppBundle(member) {
		t.Fatal("pending invitation should not grant access", err)
	}
}
