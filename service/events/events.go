// Package events is Mu's personal scheduling service. A user asks — via the
// agent ("remind me to call the dentist at 3pm") or the /events page — and Mu
// stores the event and publishes a durable fact at the appointed time.
// Subscribers deliver reminders and execute requested work. "Schedule a reminder" and "create an event" are the same thing here.
package events

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/data"
	"mu/internal/event"
	"mu/internal/group"
	"mu/internal/service"
)

// Event is a scheduled reminder owned by a single user.
type Advance struct {
	Minutes   int    `json:"minutes"`
	Recipient string `json:"recipient"`
}

type Event struct {
	// Workflow references a pinned Studio definition; Events treats it as
	// opaque metadata, while the agent owner resolves and executes it.
	WorkflowRef      string    `json:"workflow_ref,omitempty"`
	WorkflowRevision string    `json:"workflow_revision,omitempty"`
	WorkflowCredits  int       `json:"workflow_credits,omitempty"`
	WorkflowCalls    int       `json:"workflow_calls,omitempty"`
	WorkflowHidden   bool      `json:"workflow_hidden,omitempty"`
	WorkflowState    string    `json:"workflow_state,omitempty"`
	WorkflowStart    time.Time `json:"workflow_start,omitempty"`
	WorkflowLastRun  time.Time `json:"workflow_last_run,omitempty"`

	Advance         Advance   `json:"advance,omitempty"`
	AdvanceFor      time.Time `json:"advance_for,omitempty"`
	AdvanceRevision int       `json:"advance_revision,omitempty"`

	// Legacy feature payload fields remain in the persisted schema so existing
	// schedules retain their settings. Agent owns their interpretation; Events
	// treats them as opaque data and only advances the schedule.
	ResearchDigest string    `json:"research_digest,omitempty"`
	ResearchReport string    `json:"research_report,omitempty"`
	Plan           bool      `json:"plan,omitempty"`
	LastBrief      time.Time `json:"last_brief,omitempty"`
	MaxCredits     int       `json:"max_credits,omitempty"`
	WorldNews      *bool     `json:"world_news,omitempty"`
	Builtin        bool      `json:"builtin,omitempty"`
	Kind           string    `json:"kind,omitempty"`
	Zone           string    `json:"zone,omitempty"`
	Paused         bool      `json:"paused,omitempty"`
	Sequence       int       `json:"sequence,omitempty"`
	ID             string    `json:"id"`
	Owner          string    `json:"owner"`
	Title          string    `json:"title"`
	When           time.Time `json:"when"`
	Note           string    `json:"note,omitempty"`
	// Source is a stable, owner-scoped route back to the record this event was
	// deliberately created from. It is only set by trusted product composition,
	// never by the public Events service.
	Source string `json:"source,omitempty"`
	// Minutes is how long the event lasts. Zero means the half hour the .ics
	// export has always assumed, so events stored before this existed keep the
	// meaning they were saved with.
	Minutes int `json:"minutes,omitempty"`
	// Repeat makes this a standing instruction rather than a one-off: see
	// repeat.go. Empty fires once.
	Repeat string `json:"repeat,omitempty"`
	// Prompt turns firing into work. When set, the agent runs it and delivers
	// the answer — which is what makes "every morning, brief me" possible on a
	// server that stays up.
	Prompt  string    `json:"prompt,omitempty"`
	Created time.Time `json:"created"`
	Fired   bool      `json:"fired"`
	FiredAt time.Time `json:"fired_at,omitempty"`
}

const storeKey = "events.json"

// retention is how long fired events are kept before being pruned.
const retention = 30 * 24 * time.Hour

var (
	mu     sync.RWMutex
	events = map[string]*Event{}
)

// Load reads persisted events, registers the go-micro service (which makes
// Create/List available to the agent, MCP and REST), and starts the scheduler.
func Load() {
	mu.Lock()
	var list []*Event
	if err := data.LoadJSON(storeKey, &list); err == nil {
		for _, e := range list {
			if e != nil && e.ID != "" {
				events[e.ID] = e
			}
		}
	}
	mu.Unlock()

	if err := service.Register(Spec); err != nil {
		app.Log("events", "service register failed: %v", err)
	}
	go scheduler()
	go refreshLaunches()
	go refreshBankDays()
}

// saveLocked persists the store. Callers must hold mu.
func saveLocked() {
	list := make([]*Event, 0, len(events))
	for _, e := range events {
		list = append(list, e)
	}
	if err := data.SaveJSON(storeKey, list); err != nil {
		app.Log("events", "save failed: %v", err)
	}
}

// Create schedules an event for owner at the given time.
func Create(owner, title string, when time.Time, note string) (*Event, error) {
	return CreateFor(owner, title, when, note, 0)
}

// CreateFor schedules an event of a given length in minutes. Zero takes the
// default.
func CreateFor(owner, title string, when time.Time, note string, minutes int) (*Event, error) {
	return CreateStanding(owner, title, when, note, minutes, "", "")
}

// CreateStanding schedules an event that may repeat, and may run a prompt
// through the agent when it fires.
func CreateStanding(owner, title string, when time.Time, note string, minutes int, repeat, prompt string, zones ...string) (*Event, error) {
	return CreateScheduled(owner, title, when, note, minutes, repeat, prompt, Advance{}, zones...)
}

func CreateScheduled(owner, title string, when time.Time, note string, minutes int, repeat, prompt string, advance Advance, zones ...string) (*Event, error) {
	return createScheduled(owner, title, when, note, "", minutes, repeat, prompt, advance, zones...)
}

// CreateWithSource schedules an ordinary event while preserving a same-origin
// source route. The composing product validates ownership before this is
// reached; Events only owns the generic source reference it persists.
func CreateWithSource(owner, title string, when time.Time, note, source string) (*Event, error) {
	if !validSource(source) {
		return nil, fmt.Errorf("a valid source is required")
	}
	return createScheduled(owner, title, when, note, source, 0, "", "", Advance{})
}

func createScheduled(owner, title string, when time.Time, note, source string, minutes int, repeat, prompt string, advance Advance, zones ...string) (*Event, error) {
	if err := validAdvance(advance, prompt); err != nil {
		return nil, err
	}
	owner = strings.TrimSpace(owner)
	title = strings.TrimSpace(title)
	if owner == "" {
		return nil, fmt.Errorf("sign in to schedule events")
	}
	if title == "" {
		return nil, fmt.Errorf("a title is required")
	}
	if when.IsZero() {
		return nil, fmt.Errorf("a valid time is required")
	}
	e := &Event{
		Advance: advance,
		ID:      uuid.New().String(),
		Owner:   owner,
		Title:   title,
		When:    when.UTC(),
		Note:    strings.TrimSpace(note),
		Source:  source,
		Minutes: minutes,
		Repeat:  ParseRepeat(repeat),
		Prompt:  strings.TrimSpace(prompt),
		Created: time.Now().UTC(),
	}
	// Preserve the owner’s timezone for confirmations as well as recurrence.
	zone := recurringZone(owner)
	if len(zones) > 0 {
		zone = zones[0]
		if _, err := time.LoadLocation(zone); err != nil || zone == "" || zone == "Local" {
			return nil, fmt.Errorf("invalid schedule timezone")
		}
	}
	if loc, err := time.LoadLocation(zone); zone != "" && err == nil {
		e.Zone = zone
		e.When = when.In(loc)
	}

	mu.Lock()
	events[e.ID] = e
	list := make([]*Event, 0, len(events))
	for _, v := range events {
		list = append(list, v)
	}
	err := data.CommitJSON(storeKey, list, event.Record{Type: "events.changed", Service: "events", Account: owner, Resource: e.ID, Version: fmt.Sprint(e.Sequence)})
	if err != nil {
		delete(events, e.ID)
		mu.Unlock()
		return nil, err
	}
	snapshot := *e
	mu.Unlock()
	return &snapshot, nil
}

// List returns owner's events, soonest first.
func List(owner string) []*Event {
	mu.RLock()
	defer mu.RUnlock()
	var out []*Event
	for _, e := range events {
		if e.Owner == owner {
			cp := *e
			out = append(out, &cp)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].When.Before(out[j].When) })
	return out
}

// Upcoming returns owner's not-yet-fired events, soonest first.
func Upcoming(owner string) []*Event {
	var out []*Event
	for _, e := range List(owner) {
		if !e.Fired && !e.Paused {
			out = append(out, e)
		}
	}
	return out
}

// Cancel removes an event the owner owns.
func Cancel(owner, id string) error {
	mu.Lock()
	defer mu.Unlock()
	e := events[id]
	if e == nil || e.Owner != owner {
		return fmt.Errorf("event not found")
	}
	if e.Kind != "" {
		e.Paused = true
	} else {
		delete(events, id)
	}
	saveLocked()
	return nil
}

func scheduler() {
	// A short cadence so reminders land close to their minute without a busy
	// loop. Runs once immediately, then every second.
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		fireDue()
		<-t.C
	}
}

// fireDue marks every due event fired (under lock, persisting once) then
// delivers them outside the lock so a slow channel can't block the store.
func fireDue() { fireDueAt(time.Now().UTC()) }

func fireDueAt(now time.Time) {
	var due []*Event
	var facts []event.Record

	mu.Lock()
	changed := false
	previous := make(map[string]*Event, len(events))
	for id, e := range events {
		cp := *e
		previous[id] = &cp
	}
	for id, e := range events {
		// Membership deletion is the durable retirement marker. Prune before
		// firing or rescheduling, including orphaned records loaded on restart.
		if strings.HasPrefix(e.Owner, "group:") {
			if err := group.Load(); err != nil {
				continue
			}
			if _, ok := group.FromScope(e.Owner); !ok {
				delete(events, id)
				changed = true
				continue
			}
		}
		if !e.Fired && !e.Paused && e.Advance.Minutes > 0 && e.When.After(now) && !e.When.Add(-time.Duration(e.Advance.Minutes)*time.Minute).After(now) && (!e.AdvanceFor.Equal(e.When) || e.AdvanceRevision != e.Sequence) {
			e.AdvanceFor, e.AdvanceRevision = e.When, e.Sequence
			changed = true
			facts = append(facts, event.Record{Type: event.ScheduleAdvance, Service: "events", Account: e.Owner, Resource: e.ID, Version: fmt.Sprint(e.Sequence), Data: map[string]interface{}{"when": e.When, "recipient": e.Advance.Recipient, "title": e.Title, "note": e.Note}})
		}
		if !e.Fired && !e.Paused && !e.When.After(now) {
			e.Fired = true
			e.FiredAt = now
			cp := *e
			due = append(due, &cp)
			changed = true
			// A standing instruction books its next occurrence immediately, so
			// the schedule survives a restart between firings.
			rescheduleLocked(e, now)
		}
		// Prune long-fired events to keep the store bounded.
		if e.Fired && now.Sub(e.FiredAt) > retention {
			delete(events, id)
			changed = true
		}
	}
	if changed {
		list := make([]*Event, 0, len(events))
		for _, e := range events {
			list = append(list, e)
		}
		for _, e := range due {
			facts = append(facts, event.Record{Type: event.ScheduleDue, Service: "events", Account: e.Owner, Resource: e.ID, Version: fmt.Sprint(e.Sequence), Data: map[string]interface{}{"when": e.When, "title": e.Title, "note": e.Note, "kind": e.Kind, "agent_work": e.Prompt != ""}})
		}
		if err := data.CommitJSON(storeKey, list, facts...); err != nil {
			events = previous
			mu.Unlock()
			app.Log("events", "could not commit due schedules: %v", err)
			return
		}
	}
	mu.Unlock()

}

// Remove cancels an event the caller owns.
//
// Scheduling something you cannot unschedule is not safe to use for anything
// real: an agent could set a standing instruction to run every morning and
// nobody — including the person paying for each run — had a way to stop it.
// Create, Free and List were the whole surface.
func Remove(owner, id string) error {
	owner = strings.TrimSpace(owner)
	id = strings.TrimSpace(id)
	if owner == "" {
		return fmt.Errorf("sign in to change events")
	}
	if id == "" {
		return fmt.Errorf("which event?")
	}

	mu.Lock()
	defer mu.Unlock()

	e, ok := events[id]
	// Owner checked inside the lock and reported the same way as a missing one,
	// so this cannot be used to find out whether an id exists.
	if !ok || e.Owner != owner {
		return fmt.Errorf("no such event")
	}
	if e.Kind != "" {
		e.Paused = true
	} else {
		delete(events, id)
	}
	saveLocked()
	return nil
}

// DeleteAll removes every event an owner has scheduled.
//
// Called when the account is deleted (internal/server/hooks.go). Events lived
// on after their owner: the scheduler would keep firing a standing instruction
// for an account that no longer exists, and a deleted person's calendar stayed
// on disk.
func DeleteAll(owner string) {
	if owner == "" {
		return
	}
	mu.Lock()
	defer mu.Unlock()
	removed := 0
	for id, e := range events {
		if e != nil && e.Owner == owner {
			delete(events, id)
			removed++
		}
	}
	if removed > 0 {
		saveLocked()
		app.Log("events", "deleted %d events for %s", removed, owner)
	}
}

func recurringZone(owner string) string {
	if acc, err := auth.GetAccount(owner); err == nil && acc.Zone != "" {
		return acc.Zone
	}
	for _, e := range List(owner) {
		if e.Zone != "" {
			return e.Zone
		}
	}
	return ""
}

func validAdvance(a Advance, prompt string) error {
	if a.Minutes == 0 && a.Recipient == "" {
		return nil
	}
	if a.Minutes < 1 || a.Minutes > 10080 {
		return fmt.Errorf("advance minutes must be between 1 and 10080")
	}
	if a.Recipient != "user" && a.Recipient != "agent" {
		return fmt.Errorf("advance recipient must be user or agent")
	}
	if a.Recipient == "agent" && strings.TrimSpace(prompt) == "" {
		return fmt.Errorf("agent preparation requires instructions")
	}
	return nil
}
