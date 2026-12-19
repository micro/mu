package auth

import (
	"mu/internal/data"
	"testing"
	"time"
)

func TestEnsureMicroRepairsLegacyAgentOnly(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, tc := range []struct {
		name                                                   string
		agent, approved, banned, admin, operator, wantApproved bool
	}{
		{"legacy", true, false, false, false, true, true},
		{"already approved", true, true, false, false, true, true},
		{"human named micro", false, false, false, false, true, false},
		{"banned", true, false, true, false, true, false},
		{"no operator", true, false, false, false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			const other = "other-agent"
			legacy := &Account{ID: MicroID, Agent: tc.agent, Approved: tc.approved, Banned: tc.banned, Admin: tc.admin, Secret: "existing-hash", Name: "Micro", Created: time.Now()}
			mutex.Lock()
			old := accounts
			accounts = map[string]*Account{MicroID: legacy, other: {ID: other, Agent: true}}
			if tc.operator {
				accounts["human-operator"] = &Account{ID: "human-operator", Admin: true}
			}
			mutex.Unlock()
			t.Cleanup(func() { mutex.Lock(); accounts = old; mutex.Unlock() })
			if err := EnsureMicro(); err != nil {
				t.Fatal(err)
			}
			a, _ := GetAccount(MicroID)
			if a.Approved != tc.wantApproved || a.Agent != tc.agent || a.Banned != tc.banned || a.Admin != tc.admin || a.EmailVerified || a.Secret != legacy.Secret {
				t.Fatal("repair changed fields other than the intended approval")
			}
			otherAccount, _ := GetAccount(other)
			if otherAccount.Approved {
				t.Fatal("repair approved an unrelated account")
			}
			if tc.wantApproved && !tc.approved {
				var saved map[string]*Account
				if err := data.LoadJSON("accounts.json", &saved); err != nil || saved[MicroID] == nil || !saved[MicroID].Approved || saved[MicroID].Admin || saved[other].Approved {
					t.Fatalf("legacy approval not durably saved: %v", err)
				}
			}
			if err := EnsureMicro(); err != nil {
				t.Fatal("repair is not idempotent", err)
			}
		})
	}
}
