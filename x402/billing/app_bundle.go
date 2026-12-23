package billing

import (
	"time"

	"mu/internal/group"
)

// AppBundle checks paid periods, not available spend. A personal plan
// belongs to one person. Only a group plan covers its accepted members.
// Never return a billing principal to the app or switch the caller's identity.
func AppBundle(account string) bool {
	if account == "" {
		return false
	}
	if _, scoped := group.FromScope(account); scoped {
		return false
	}
	if Monthly(account).Invoice != "" {
		return true
	}
	groups, _, err := group.List(account)
	if err != nil || len(groups) == 0 {
		return false
	}
	return withLedger(func(l *ledger) bool {
		now := time.Now().UTC()
		for _, g := range groups {
			if monthly(l, group.Scope(g.ID), now).Invoice != "" {
				return true
			}
		}
		return false
	})
}

func AppPlansAvailable() bool {
	_, starter := SubscriptionPlan("starter")
	_, pro := SubscriptionPlan("pro")
	return starter || pro
}
