// Package tasks is the list of what is to be done — yours, or your agent's.
//
// Everything else here answers a question the moment it is asked: news now,
// weather now, a search now. An agent that only answers is a lookup service.
// Work that outlives the conversation had nowhere to live: events schedules
// something for a time, which is a clock, not a list, and db holds records with
// no shared shape, so every caller invents its own.
//
// A task is the missing furniture. It has a state, so it can be picked up and
// put down; it has an owner and an assignee, so it can be handed to the agent;
// and it keeps its result, so what the agent did is still there tomorrow. That
// is the difference between asking an agent a question and giving it a job.
//
// Records live in userdb like every other per-user thing, so ownership and the
// private model are the ones the rest of Mu already uses. Identity comes from
// the call context, never a request field.
package tasks

import (
	"encoding/json"
	"errors"
	"fmt"
	"mu/internal/model"
	"sort"
	"strings"
	"time"

	"mu/internal/app"
	"mu/internal/event"
	"mu/internal/userdb"
)

const (
	ns         = "tasks"
	collection = "tasks"
)

// Failed and blocked work needs attention before another attempt. Keeping it
// separate from todo prevents ordinary pickup from replaying uncertain actions.
const (
	StatusCanceled = "canceled"
	StatusTodo     = "todo"
	StatusDoing    = "doing"
	StatusDone     = "done"
	StatusFailed   = "failed"
	StatusBlocked  = "blocked"
)

// Assignee values. A task is yours unless you hand it over.
const (
	Me    = "me"
	Agent = "agent"
)

// Task is one piece of work.
// Step is one tool the agent ran while working on a task.
type Step struct {
	ID       string    `json:"id,omitempty"`
	Started  time.Time `json:"started,omitempty"`
	Finished time.Time `json:"finished,omitempty"`
	Status   string    `json:"status,omitempty"`
	Args     string    `json:"args,omitempty"`
	Output   string    `json:"output,omitempty"`
	Error    string    `json:"error,omitempty"`
	Tool     string    `json:"tool"`
	Detail   string    `json:"detail,omitempty"` // the argument worth showing, if any
	OK       bool      `json:"ok"`
	Seconds  float64   `json:"seconds"`
}

type Task struct {
	AssignedBy string      `json:"assigned_by,omitempty"`
	Member     string      `json:"member,omitempty"`
	Occurrence *Occurrence `json:"occurrence,omitempty"`
	Attempts   []Attempt   `json:"attempts,omitempty"`
	Archived   bool        `json:"archived,omitempty"`
	ID         string      `json:"id"`
	Title      string      `json:"title"`
	Detail     string      `json:"detail,omitempty"`
	Status     string      `json:"status"`
	Assignee   string      `json:"assignee"`
	Result     string      `json:"result,omitempty"`
	Due        time.Time   `json:"due,omitempty"`
	Created    time.Time   `json:"created"`
	Updated    time.Time   `json:"updated"`
	Owner      string      `json:"owner"`
	// Steps is what the agent did, in order — the tools it ran and whether
	// each worked. Without it a finished task is a paragraph with no way to
	// tell whether it was researched or invented.
	Steps []Step `json:"steps,omitempty"`

	// Thread is the conversation this came out of, where there was one.
	//
	// Work does not usually start on a task page. Somebody writes in and asks
	// for something that takes an hour, and what should happen is that a task
	// is made and the answer comes back where they asked — not onto a page
	// they were not looking at and have no reason to check.
	//
	// A thread id and nothing else, because this service does not know what a
	// conversation is. internal/thread holds that, whoever put the answer
	// there reads it, and a task with no origin is an ordinary task somebody
	// wrote down.
	Thread string `json:"thread,omitempty"`

	// Agent is which agent this was given to, when it was given to a
	// particular one.
	//
	// Assignee already says whether a person or an agent is doing this, and it
	// is deliberately not this field: it has two values that the page and the
	// tools both read, and overloading it to sometimes hold an id would change
	// what an existing task means. So this is separate and empty is the
	// ordinary case — whichever agent an instance runs by default.
	//
	// An opaque string here, like Thread. This service does not know what an
	// agent is and must not: it records who the work is for and says so on the
	// bus, and the agent layer is what resolves a name to an instruction and a
	// tool scope. A service that looked one up would be a service calling an
	// agent.
	Agent    string    `json:"agent,omitempty"`
	Delivery *Delivery `json:"delivery,omitempty"`
}

// Open reports whether the task is still to be done.
func (t *Task) Open() bool {
	return t.Status != StatusDone && t.Status != StatusCanceled && !t.Archived
}

// Create adds a task.
func Create(owner, title, detail, assignee string, due time.Time) (*Task, error) {
	return CreateOn(owner, "", "", title, detail, assignee, due)
}

// CreateOn adds a task that came out of a conversation, so the answer can go
// back to it, and optionally names the agent it was handed to.
//
// See Task.Thread and Task.Agent. Both are empty for a task somebody wrote on
// the page, which is what Create passes.
func CreateOn(owner, threadID, agentID, title, detail, assignee string, due time.Time) (*Task, error) {
	return createTask(owner, threadID, agentID, title, detail, assignee, due, "", "")
}
func createTask(owner, threadID, agentID, title, detail, assignee string, due time.Time, actor, member string) (*Task, error) {
	if owner == "" {
		return nil, fmt.Errorf("sign in to use tasks")
	}
	title = strings.TrimSpace(title)
	if title == "" {
		return nil, fmt.Errorf("a task needs a title")
	}

	fields := map[string]any{
		"title":    title,
		"status":   StatusTodo,
		"assignee": normaliseAssignee(assignee),
		"created":  stamp(now()),
		"updated":  stamp(now()),
	}
	if actor != "" {
		fields["assigned_by"] = actor
		fields["member"] = member
	}
	if detail = strings.TrimSpace(detail); detail != "" {
		fields["detail"] = detail
	}
	if threadID = strings.TrimSpace(threadID); threadID != "" {
		fields["thread"] = threadID
	}
	if agentID = strings.TrimSpace(agentID); agentID != "" {
		fields["agent"] = agentID
	}
	if !due.IsZero() {
		fields["due"] = stamp(due)
	}

	rec, err := userdb.Create(ns, owner, collection, fields, false)
	if err != nil {
		return nil, err
	}
	made := toTask(rec.ID, rec.Owner, rec.Data)
	index(made)
	return made, nil
}

// List returns the caller's tasks. status filters to one state; empty returns
// everything. Open tasks come first and oldest first within that, because a
// list of work is read from the top.
func List(owner, status string) []*Task {
	if owner == "" {
		return nil
	}
	where := map[string]any{"schedule_id": map[string]any{"exists": false}}
	if status != "" {
		where["status"] = status
	}
	recs, err := userdb.List(ns, owner, collection, "mine", where, "", "", 0)
	if err != nil {
		return nil
	}

	out := make([]*Task, 0, len(recs))
	for _, r := range recs {
		out = append(out, toTask(r.ID, r.Owner, r.Data))
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Open() != out[j].Open() {
			return out[i].Open()
		}
		if out[i].Open() {
			return out[i].Created.Before(out[j].Created)
		}
		return out[i].Updated.After(out[j].Updated) // finished: most recent first
	})
	return out
}

// Get returns one task the caller owns.
func Get(owner, id string) (*Task, error) {
	if owner == "" {
		return nil, fmt.Errorf("sign in to use tasks")
	}
	rec, err := userdb.Get(ns, owner, collection, strings.TrimSpace(id))
	if err != nil {
		return nil, fmt.Errorf("no such task")
	}
	return toTask(rec.ID, rec.Owner, rec.Data), nil
}

// Next returns the task an agent should pick up: the oldest ready task assigned
// to it. This is the whole point of the assignee field — an agent asking "what
// should I be doing?" gets an answer without a person having to say it again.
func Next(owner string) *Task {
	if owner == "" {
		return nil
	}
	// Filter before the storage limit, so recent personal or finished work
	// cannot hide the oldest ready task.
	recs, err := userdb.List(ns, owner, collection, "mine", map[string]any{
		"status": StatusTodo, "assignee": Agent,
		"delivery_pending": map[string]any{"ne": true},
	}, "created", "asc", 1)
	if err != nil || len(recs) == 0 {
		return nil
	}
	return toTask(recs[0].ID, recs[0].Owner, recs[0].Data)
}

// Update changes a task. Empty strings leave a field as it was, so an agent
// finishing a task sends a status and a result without having to restate the
// title it was given.
// Update edits a task. runSteps is variadic so a run can record what the agent
// did without every other caller having to pass an empty slice for something
// only a run produces.
func Update(owner, id, title, detail, status, assignee, result string, runSteps ...[]Step) (*Task, error) {
	runMu.Lock()
	defer runMu.Unlock()
	return update(owner, id, title, detail, status, assignee, result, nil, runSteps...)
}

// update is called with runMu held, so edits cannot overwrite a claim or receipt.
func update(owner, id, title, detail, status, assignee, result string, extra map[string]any, runSteps ...[]Step) (*Task, error) {
	existing, err := Get(owner, id)
	if err != nil {
		return nil, err
	}

	if existing.Occurrence != nil {
		return nil, fmt.Errorf("manage this execution through its schedule")
	}
	if status != "" && !validStatus(status) {
		return nil, fmt.Errorf("status must be %s, %s, %s, %s or %s", StatusTodo, StatusDoing, StatusDone, StatusFailed, StatusBlocked)
	}

	fields := map[string]any{
		"title":    firstNonEmpty(strings.TrimSpace(title), existing.Title),
		"status":   firstNonEmpty(strings.TrimSpace(status), existing.Status),
		"assignee": existing.Assignee,
		"created":  stamp(existing.Created),
		"updated":  stamp(now()),
	}
	if existing.AssignedBy != "" {
		fields["assigned_by"] = existing.AssignedBy
		fields["member"] = existing.Member
	}
	fields["attempts"] = encodeAttempts(existing.Attempts)
	fields["archived"] = existing.Archived
	if assignee != "" {
		fields["assignee"] = normaliseAssignee(assignee)
	}
	if d := firstNonEmpty(strings.TrimSpace(detail), existing.Detail); d != "" {
		fields["detail"] = d
	}
	if r := firstNonEmpty(strings.TrimSpace(result), existing.Result); r != "" {
		fields["result"] = r
	}
	if !existing.Due.IsZero() {
		fields["due"] = stamp(existing.Due)
	}
	// Carried forward: an edit is not a reason to forget what the agent did,
	// or where the work came from. Both are written once and never sent again,
	// so a field left out here is a field an ordinary edit deletes.
	if enc := encodeSteps(existing.Steps); enc != "" {
		fields["steps"] = enc
	}
	if existing.Thread != "" {
		fields["thread"] = existing.Thread
	}
	if existing.Agent != "" {
		fields["agent"] = existing.Agent
	}
	// Including who it was given to. Run's first act is to move the task to
	// "doing" through here, so a field this does not carry is one that never
	// survives being started — the agent reached the bus, because Run read the
	// task before updating it, and the stored task forgot immediately. What
	// that loses is the record: /tasks could not say which agent did the work,
	// and finishTask writing the result would have dropped it again.
	if len(runSteps) > 0 {
		fields["steps"] = encodeSteps(runSteps[0])
	}

	if existing.Delivery != nil {
		fields["delivery"] = encodeDelivery(existing.Delivery)
		fields["delivery_pending"] = true
		fields["delivery_id"] = existing.Delivery.ID
	}
	for key, value := range extra {
		if value == nil {
			delete(fields, key)
		} else {
			fields[key] = value
		}
	}
	var facts []event.Record
	if status == StatusDoing && existing.Status != StatusDoing {
		encoded, _ := fields["attempts"].(string)
		attempts := decodeAttempts(encoded)
		version := ""
		if len(attempts) > 0 {
			version = attempts[len(attempts)-1].ID
		}
		facts = append(facts, event.Record{Type: event.TaskStarted, Service: "tasks", Account: owner, Resource: existing.ID, Version: version})
	}
	rec, err := userdb.Update(ns, owner, collection, existing.ID, fields, false, facts...)
	if err != nil {
		return nil, err
	}
	// Indexed on every update, because a task's Result — the thing most worth
	// finding again — only exists after the run that produced it.
	changed := toTask(rec.ID, rec.Owner, rec.Data)
	index(changed)
	return changed, nil
}

// Remove deletes a task the caller owns.
func Remove(owner, id string) error {
	runMu.Lock()
	defer runMu.Unlock()
	if owner == "" {
		return fmt.Errorf("sign in to use tasks")
	}
	id = strings.TrimSpace(id)
	if t, err := Get(owner, id); err == nil && t.Status == StatusDoing {
		return fmt.Errorf("stop the running task first")
	}
	if err := userdb.Delete(ns, owner, collection, id); err != nil {
		return err
	}
	// After the store confirms. Unindexing a task the store then refused to
	// delete would hide one that is still on the list.
	unindex(owner, id)
	return nil
}

// Render writes tasks the way a model should read them: what to do, what state
// it is in, and what came of it.
func Render(ts []*Task) string {
	if len(ts) == 0 {
		return "No tasks."
	}
	var b strings.Builder
	for _, t := range ts {
		fmt.Fprintf(&b, "- [%s] %s", t.Status, t.Title)
		if t.Assignee == Agent {
			b.WriteString(" (assigned to the agent)")
		}
		if !t.Due.IsZero() {
			fmt.Fprintf(&b, " — due %s", t.Due.UTC().Format("2006-01-02 15:04 UTC"))
		}
		fmt.Fprintf(&b, "\n  id: %s\n", t.ID)
		if t.Detail != "" {
			fmt.Fprintf(&b, "  %s\n", t.Detail)
		}
		if t.Result != "" {
			fmt.Fprintf(&b, "  result: %s\n", t.Result)
		}
	}
	return b.String()
}

func validStatus(s string) bool {
	return s == StatusCanceled || s == StatusTodo || s == StatusDoing || s == StatusDone || s == StatusFailed || s == StatusBlocked
}

// normaliseAssignee accepts the words a person or a model would use and lands
// on one of two answers. Anything unrecognised is you: handing work to an agent
// should be something you said, not something that was assumed.
func normaliseAssignee(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case Agent, "bot", "ai", "mu":
		return Agent
	default:
		return Me
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// stamp formats a time for storage with sub-second precision. Seconds are not
// enough: two tasks added in the same second compared equal, and the list then
// showed them in whatever order the store happened to return.
func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

func toTask(id, owner string, d map[string]any) *Task {
	str := func(k string) string {
		v, _ := d[k].(string)
		return v
	}
	when := func(k string) time.Time {
		t, _ := time.Parse(time.RFC3339Nano, str(k))
		return t
	}
	status := str("status")
	if !validStatus(status) {
		status = StatusTodo
	}
	return &Task{
		AssignedBy: str("assigned_by"), Member: str("member"), Occurrence: decodeOccurrence(d),
		ID: id, Title: str("title"), Detail: str("detail"),
		Attempts: decodeAttempts(str("attempts")), Archived: d["archived"] == true,
		Status: status, Assignee: normaliseAssignee(str("assignee")),
		Result: str("result"), Due: when("due"),
		Created: when("created"), Updated: when("updated"), Owner: owner,
		Steps: decodeSteps(str("steps")), Thread: str("thread"),
		Agent: str("agent"), Delivery: decodeDelivery(str("delivery")),
	}
}

// Steps are stored as JSON text. Handing a []Step to the store as a
// map[string]any value means reading back []interface{} of
// map[string]interface{}, and decoding that by hand is how a field quietly
// turns into a list of zeroes.
func decodeSteps(raw string) []Step {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var out []Step
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil
	}
	return out
}

func encodeSteps(steps []Step) string {
	if len(steps) == 0 {
		return ""
	}
	b, err := json.Marshal(steps)
	if err != nil {
		return ""
	}
	return string(b)
}

// now is overridable so ordering can be tested without waiting.
var now = time.Now

// StepDetail picks the one argument worth showing beside a tool name.
//
// "web_search" says less than "web_search · latest AI news", and the argument
// that carries the meaning is almost always the query. Everything else — ids,
// coordinates, limits — is noise in a line meant to be read at a glance, and
// some of it is the caller's own data, which does not belong in a summary.
func StepDetail(args map[string]any) string {
	for _, key := range []string{"query", "q", "prompt", "collection", "to", "title", "category", "slug"} {
		if v, ok := args[key]; ok {
			if s := strings.TrimSpace(fmt.Sprintf("%v", v)); s != "" {
				r := []rune(s)
				if len(r) > 60 {
					return string(r[:60]) + "…"
				}
				return s
			}
		}
	}
	return ""
}

// DeleteAll removes everything tasks holds for an owner.
//
// Called when the account is deleted (internal/server/hooks.go). Without it
// the records outlived the account that made them: there was no way to ask
// this store for everything one owner had, so the deletion hooks had nothing
// to call and their task list was simply left behind.
func DeleteAll(owner string) {
	if owner == "" {
		return
	}
	// The ids first: after DeleteOwner there is nothing left to read them from
	// and every one of them would stay on the index.
	var ids []string
	for _, t := range List(owner, "") {
		ids = append(ids, t.ID)
	}

	if n, err := userdb.DeleteOwner(ns, owner); err != nil {
		app.Log("tasks", "deleting %s's records: %v", owner, err)
		return
	} else if n > 0 {
		app.Log("tasks", "deleted %d records for %s", n, owner)
	}

	for _, id := range ids {
		unindex(owner, id)
	}
}

// Outcome also translates legacy stored failures when they are displayed.
func (t *Task) Outcome() string {
	const prefix = "Last run failed: "
	if strings.HasPrefix(t.Result, prefix) {
		return prefix + model.FailureMessage(errors.New(strings.TrimPrefix(t.Result, prefix)))
	}
	return t.Result
}
