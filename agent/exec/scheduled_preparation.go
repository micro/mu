package exec

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"mu/agent"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/model"
	"mu/internal/persist"
	"mu/service/mail"
	"mu/service/tasks"
)

// A result belongs to one owner, schedule revision and delivery occurrence.
// Locks serialize preparation and delivery in this process; receipts survive restart.
var scheduledLocks [64]sync.Mutex

type preparedResult struct {
	Retries    int       `json:"brief_retries,omitempty"`
	RetryAfter time.Time `json:"brief_retry_after,omitempty"`
	MessageID  string    `json:"message_id,omitempty"`
	State      string    `json:"state"`
	Answer     string    `json:"answer,omitempty"`
	Failure    string    `json:"failure,omitempty"`
	ReadyAt    time.Time `json:"ready_at,omitempty"`
}

func preparationKey(r request) (string, byte) {
	sum := sha256.Sum256([]byte(r.Account + "\x00" + r.ID + "\x00" + r.Revision + "\x00" + r.Due.UTC().Format(time.RFC3339Nano)))
	return "work/prepared/" + hex.EncodeToString(sum[:]) + ".json", sum[0] % 64
}

func consumePrepared(r request) error {
	return consumePreparedWith(r, agent.PrepareScheduled, agent.ScheduledCurrent, deliver)
}

func consumePreparedWith(r request, prepare func(string, string, string, time.Time) (bool, string, error), current func(string, string, string) bool, send func(request, string, error) error) error {
	key, slot := preparationKey(r)
	scheduledLocks[slot].Lock()
	defer scheduledLocks[slot].Unlock()
	var result preparedResult
	b, err := persist.Read(key)
	if err == nil {
		if err = json.Unmarshal(b, &result); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	syncTask := func() error {
		_, err := tasks.RecordOccurrence(r.Account, r.Title, r.Due, tasks.Occurrence{Key: key, Schedule: r.ID, Revision: r.Revision, State: result.State, Failure: result.Failure, MessageID: result.MessageID}, result.Answer)
		return err
	}
	save := func() error {
		b, err := json.Marshal(result)
		if err != nil {
			return err
		}
		if err := persist.Write(key, b); err != nil {
			return err
		}
		return syncTask()
	}
	if r.RetryBrief {
		// Old runs can be "done" with an error because the failure notice was delivered.
		failed := result.Failure != "" && (result.State == "done" || result.State == "delivery_failed" || result.State == "ready")
		resume := result.State == "ready" && result.Retries > 0 && result.Answer != "" && result.Failure == ""
		if (!failed && !resume) || !current(r.Account, r.ID, r.Revision) {
			return nil
		}
		if !resume {
			if result.Retries >= 3 || time.Now().Before(result.RetryAfter) {
				return nil
			}
			result.Retries++
			result.RetryAfter = time.Now().Add(time.Duration(result.Retries) * 5 * time.Minute)
			if err := save(); err != nil {
				return err
			}
			if strings.TrimSpace(result.Answer) == "" {
				_, answer, err := prepare(r.Account, r.ID, r.Revision, r.Due)
				if err != nil || strings.TrimSpace(answer) == "" {
					return err
				}
				result.Answer = answer
			} else if result.State == "delivery_failed" {
				// Reuse the original ID if mail was stored before the sender returned an error.
				suffix := "@" + mail.ConfiguredDomain() + ">"
				if strings.HasPrefix(result.MessageID, "<schedule-") && strings.HasSuffix(result.MessageID, suffix) {
					r.EventID = strings.TrimSuffix(strings.TrimPrefix(result.MessageID, "<schedule-"), suffix)
				}
			}
			result.State, result.Failure = "ready", ""
			result.MessageID = "<schedule-" + r.EventID + "@" + mail.ConfiguredDomain() + ">"
			if err := save(); err != nil {
				return err
			}
		} else {
			r.EventID = strings.TrimSuffix(strings.TrimPrefix(result.MessageID, "<schedule-"), "@"+mail.ConfiguredDomain()+">")
		}
	}
	if !current(r.Account, r.ID, r.Revision) {
		if result.State == "" {
			return nil
		}
		if result.State != "done" && result.State != "delivery_failed" {
			result.State = "canceled"
			return save()
		}
		return syncTask()
	}
	if result.State == "canceled" {
		return syncTask()
	}
	if result.State == "done" || result.State == "delivering" || result.State == "delivery_failed" {
		return syncTask()
	}
	if result.State == "" {
		release := tasks.BeginPreparation(r.Account, key)
		defer release()
		result.State = "started"
		if err := save(); err != nil {
			return err
		}
		_, result.Answer, err = prepare(r.Account, r.ID, r.Revision, r.Due)
		if err != nil {
			result.Failure = model.FailureMessage(err)
		}
		result.State, result.ReadyAt = "ready", time.Now().UTC()
		if err := save(); err != nil {
			return err
		}
	} else if result.State == "started" {
		result.State, result.Failure = "ready", "Preparation was interrupted. It was not automatically repeated."
		if err := save(); err != nil {
			return err
		}
	}
	if r.Preparing {
		return syncTask()
	}
	if time.Now().Before(r.Due) {
		return fmt.Errorf("scheduled delivery is not due")
	}
	if !current(r.Account, r.ID, r.Revision) {
		result.State = "canceled"
		return save()
	}
	// An intentional no-op has no Inbox delivery. Keep the completed run, but
	// never reserve a message ID or call the sender for an empty result.
	if strings.TrimSpace(result.Answer) == "" && result.Failure == "" {
		result.State, result.MessageID = "done", ""
		return save()
	}
	// Reserve external delivery before sending: a restart must not duplicate it.
	result.State = "delivering"
	if r.EventID != "" {
		result.MessageID = "<schedule-" + r.EventID + "@" + mail.ConfiguredDomain() + ">"
	}
	if err := save(); err != nil {
		return err
	}
	var failure error
	if result.Failure != "" {
		failure = fmt.Errorf("%s", result.Failure)
	}
	if time.Since(r.Due) > time.Minute {
		app.Log("work", "scheduled delivery late: schedule=%s delay=%s", r.ID, time.Since(r.Due).Round(time.Second))
	}
	if err := send(r, result.Answer, failure); err != nil {
		result.State = "delivery_failed"
		result.Failure = model.FailureMessage(err)
		return save()
	}
	result.State = "done"
	return save()
}

// Recover persisted failures on startup and during the day, including across releases.
// Keep this independent from ordinary task delivery, which must not wait on a model.
func retryMorningBriefs() {
	for {
		for _, acc := range auth.AllAccounts() {
			if acc == nil || acc.Banned {
				continue
			}
			e := agent.Brief(acc.ID)
			if e == nil || e.Paused || e.LastBrief.IsZero() {
				continue
			}
			due := e.LastBrief
			now := time.Now()
			loc, err := time.LoadLocation(e.Zone)
			if err != nil {
				loc = time.UTC
			}
			if now.Before(due.Add(time.Minute)) || now.In(loc).YearDay() != due.In(loc).YearDay() || now.Sub(due) > 12*time.Hour {
				continue
			}
			r := request{Account: acc.ID, ID: e.ID, Revision: fmt.Sprint(e.Sequence), Title: e.Title, Due: due, RetryBrief: true}
			key, _ := preparationKey(r)
			// Use a separate stable ID from any failure notice already in the inbox.
			r.EventID = "brief-" + strings.TrimSuffix(strings.TrimPrefix(key, "work/prepared/"), ".json")
			if err := consumePreparedWith(r, agent.RetryMorningBrief, agent.ScheduledCurrent, deliver); err != nil {
				app.Log("work", "brief recovery %s: %v", e.ID, err)
			}
		}
		time.Sleep(5 * time.Minute)
	}
}
