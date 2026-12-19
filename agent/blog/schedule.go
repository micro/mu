package blog

import (
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"time"

	"mu/agent/schedule"
	"mu/internal/api"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/data"
	"mu/internal/model"
	"mu/service/events"
)

const ScheduleKind = "blog_editorial"
const ScheduleID = "system-blog-editorial"

// Stagger the hourly check with Social at the top of the hour. The existing
// per-topic minimum publication interval and daily cap still decide whether
// anything should be generated.
func Definition() schedule.System {
	return schedule.System{Owner: auth.MicroID, ID: ScheduleID, Kind: ScheduleKind, Title: "Blog editorial update", Minute: 30}
}

func EnsureSchedule(now time.Time) error {
	if !model.BlogEnabled() || !opinionsEnabled() {
		return nil
	}
	return Definition().EnsureHourly(now)
}

func postingBlock() string {
	if !model.BlogEnabled() || !opinionsEnabled() {
		return "Disabled"
	}
	if !model.Configured() {
		return "No model configured"
	}
	acc, err := auth.GetAccount(auth.MicroID)
	if err != nil || !acc.Agent || acc.System || acc.Banned {
		return "Micro agent account unavailable or banned"
	}
	return ""
}

// Work receipts prevent replay of an occurrence. The checkpoint also prevents
// a backlog of distinct due events or a restart consuming multiple paid
// attempts in the same hour. Never claim a paid attempt before eligibility.
const checkpointKey = "blog-editorial.json"

type checkpoint struct {
	LastCheck     time.Time `json:"last_check"`
	LastAttempt   time.Time `json:"last_attempt"`
	LastPublished time.Time `json:"last_published"`
	Outcome       string    `json:"outcome"`
}

var runMu sync.Mutex

func loadCheckpoint() (checkpoint, error) {
	var c checkpoint
	b, err := data.LoadFile(checkpointKey)
	if os.IsNotExist(err) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	// Unlike recoverable display caches, do not quarantine an unreadable
	// spend guard and treat the next invocation as a first run.
	err = json.Unmarshal(b, &c)
	return c, err
}

func RunSchedule(e *events.Event, revision string, due time.Time) {
	if !Definition().Due(e, revision, due) {
		return
	}
	// A persisted due event can be replayed before the server finishes
	// registering its tools. Wait on the existing readiness signal.
	api.WaitForTools(30 * time.Second)
	if reason := postingBlock(); reason != "" {
		return
	}
	if !api.HasTool("blog_create") {
		app.Log("opinion", "editorial blocked: Blog publication tool unavailable")
		return
	}
	if err := runCheck(time.Now(), nextOpinion, publishCategoryOpinion); err != nil {
		app.Log("opinion", "editorial run: %v", err)
	}
}

func runCheck(now time.Time, choose func(time.Time) (string, string), publish func(string) error) error {
	runMu.Lock()
	defer runMu.Unlock()
	c, err := loadCheckpoint()
	if err != nil {
		return err
	}
	hour := now.UTC().Truncate(time.Hour)
	if !c.LastCheck.Before(hour) || !c.LastAttempt.Before(hour) {
		return nil
	}
	c.LastCheck = now.UTC()
	category, reason := choose(now)
	if category == "" {
		c.Outcome = reason
		return data.SaveJSON(checkpointKey, c)
	}
	c.LastAttempt = now.UTC()
	c.Outcome = "Attempt reserved"
	if err := data.SaveJSON(checkpointKey, c); err != nil {
		return err
	}
	if err := publish(category); err != nil {
		c.Outcome = "Publication failed"
		if saveErr := data.SaveJSON(checkpointKey, c); saveErr != nil {
			return fmt.Errorf("%v; cannot record outcome: %w", err, saveErr)
		}
		return err
	}
	c.LastPublished = now.UTC()
	c.Outcome = "Published"
	return data.SaveJSON(checkpointKey, c)
}

// Status is read-only: the health page must never trigger a model call.
func Status() (bool, string) {
	if reason := postingBlock(); reason != "" {
		return reason == "Disabled", reason
	}
	var next, created time.Time
	for _, e := range events.List(auth.MicroID) {
		if Definition().Owns(e) && !e.Paused {
			next, created = e.When, e.Created
			break
		}
	}
	if next.IsZero() {
		return false, "No active editorial schedule"
	}
	c, err := loadCheckpoint()
	if err != nil {
		return false, "Editorial checkpoint unavailable"
	}
	detail := "Next check: " + next.UTC().Format("2 Jan 15:04 UTC")
	if !c.LastCheck.IsZero() {
		detail += " · Last check: " + c.LastCheck.UTC().Format("2 Jan 15:04 UTC") + " · " + c.Outcome
	}
	if !c.LastAttempt.IsZero() {
		detail += " · Last editorial attempt: " + c.LastAttempt.UTC().Format("2 Jan 15:04 UTC")
	}
	if !c.LastPublished.IsZero() {
		detail += " · Last published: " + c.LastPublished.UTC().Format("2 Jan 15:04 UTC")
	}
	last := c.LastCheck
	if last.IsZero() {
		last = created
	}
	if !last.IsZero() && time.Since(last) >= 2*time.Hour {
		return false, "No recent editorial check. " + detail
	}
	return time.Since(next) < 2*time.Minute && c.Outcome != "Attempt reserved" && c.Outcome != "Publication failed", detail
}
