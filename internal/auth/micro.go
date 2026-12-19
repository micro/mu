package auth

// The instance's own agent, as an account.
//
// Micro already behaved like one — it writes the daily opinion, it posts to the
// blog under its own name, it surfaces breaking stories — but the id was a
// display constant and nothing more. There was no accounts["micro"], so
// nothing the agent did could be attributed, metered or rate limited. Its web
// searches are paid calls to Brave that appear in no usage record and are
// charged to nobody, because there was no identity to charge.
//
// So it gets an account. Not a special case bolted beside the account system —
// the same record every other caller has, which is what makes /usage,
// /admin/usage, quota, banning and the wallet work for it without any of them
// learning a new concept.
//
// Not an admin. It was, briefly, and that was the wrong instinct: what this
// account needs is not to be *charged*, which is a billing property, and admin
// was reached for because admins happen to be exempt. That trade granted
// /admin/config — every secret on the instance — /admin/console and the power to
// delete and ban, all to avoid a balance check. The exemption is now its own
// rule in internal/quota, expressed as itself.
//
// Agent, because a person and a program are not the same caller and a system
// that cannot tell them apart will eventually mail a password reset to a
// program. An admin may well be an agent one day; that is a different claim from
// not knowing which one you are talking to.

import (
	"crypto/rand"
	"encoding/hex"

	"mu/internal/data"
	"time"
)

// Who the instance's own agent is, in one place.
//
// This was two places. app.SystemUserID and app.SystemUserName were display
// constants from before the agent had an account, and MicroID was added beside
// them when it got one — both "micro", with a comment here noting they matched
// rather than making them the same constant. So the digest published as
// app.SystemUserID through blog.CreatePost while the opinion agent published
// as MicroID through blog_create: same account, two names for it, and two
// publish paths, only one of which is metered.
//
// They live here because this is the lower layer — internal/app already
// imports internal/auth and not the other way round — and because the id is an
// account fact rather than a display one. The day the agent is renamed, or an
// instance wants its own name for it, this is the line.
const (
	MicroID   = "micro"
	MicroName = "Micro"
)

// EnsureMicro creates the instance's agent account if it is missing.
//
// After a human admin exists, never before. Account creation bootstraps the
// first account on an empty instance as admin, so creating this at boot on a
// fresh install would hand the instance to the agent and leave the person who
// runs it unable to reach /admin/config. On a new instance this simply does
// nothing until somebody signs up, which is the correct order: an instance with
// no people does not need an agent acting for them.
//
// Idempotent, and safe to call on every boot.
func EnsureMicro() error {
	// A fresh instance needs a human operator first, including before
	// repairing any legacy built-in account.
	if Operator() == "" {
		return nil
	}
	if exists, err := repairMicroApproval(); exists || err != nil {
		return err
	}

	// A secret nobody holds. The agent is reached through the instance, never by
	// signing in, so this exists to keep the record the same shape as every
	// other account rather than to be used. Random rather than empty, because an
	// empty secret is a password of "" the day somebody adds a login path that
	// forgets this account is different.
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return err
	}

	acc := &Account{
		ID:       MicroID,
		Name:     "Micro",
		Secret:   hex.EncodeToString(secret),
		Created:  time.Now(),
		Agent:    true,
		Approved: true,
	}
	return Create(acc)
}

// repairMicroApproval reconciles only the pre-existing, operator-designated
// built-in agent with the approval state used for newly created Micro
// accounts. Early releases created Micro without Approved, so the email
// verification gate later stopped native Social writes on upgraded servers.
// Never turn a human named micro into an agent, unban a moderated account,
// grant admin rights or change another account's trust. The operator can
// still ban Micro or mark it as human, and Social has its own opt-out.
func repairMicroApproval() (bool, error) {
	mutex.Lock()
	defer mutex.Unlock()
	acc, exists := accounts[MicroID]
	if !exists {
		return false, nil
	}
	if acc == nil || !acc.Agent || acc.System || acc.Banned || acc.Approved {
		return true, nil
	}
	next := *acc
	next.Approved = true
	accounts[MicroID] = &next
	if err := data.SaveJSON("accounts.json", accounts); err != nil {
		accounts[MicroID] = acc
		return true, err
	}
	return true, nil
}

// IsAgent reports whether an account is a program rather than a person.
func IsAgent(id string) bool {
	acc, err := GetAccount(id)
	return err == nil && acc.Agent
}
