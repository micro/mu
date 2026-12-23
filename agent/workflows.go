package agent

// Private Studio workflows reuse the same bounded catalogue execution path.
// They can select public-scoped owned agents, installed agents or the built-in text-only agent. Unlike a
// personal chat, these runs never inherit the owner's tools or private context.
import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/quota"
	"mu/internal/userdb"
	"mu/service/events"
)

const workflowNamespace = "studio/workflows"
const workflowCollection = "definitions"
const workflowMaxRecords = 200
const WorkflowScheduleKind = "workflow"

var errWorkflowChanged = errors.New("Workflow or price changed. Review it again before running.")

func workflowCatalogue() (Catalogue, error) {
	c, err := LoadCatalogue()
	if err != nil {
		app.Log("workflow", "catalogue unavailable: %v", err)
		return nil, errors.New("The agent catalogue is unavailable.")
	}
	return c, nil
}

type WorkflowStep struct {
	Agent       string `json:"agent"`
	Instruction string `json:"instruction"`
}

type Workflow struct {
	Ref         string
	Name        string
	Description string
	Example     string
	Steps       []WorkflowStep
	Template    bool
}

type WorkflowAgent struct {
	ID, Name string
}

type WorkflowQuote struct {
	Revision string
	Credits  int
	Calls    int
}

// The text-only default is available without an XYZ checkout. It is not the
// personal assistant with an account's tools.
func workflowAgents(owner string, c Catalogue) map[string]*Specialist {
	out := map[string]*Specialist{
		"micro-text": {Slug: "micro-text", Kind: "agent", Name: "Micro (text only)", Calls: 1, instructions: "Complete the assigned step using only the supplied information."},
	}
	for key, a := range c {
		if a.Kind == "agent" && a.Available() {
			out[key] = a
		}
	}
	// An owned hosted agent with an explicit public-only scope can participate.
	// Never fall back to all tools, silently narrow a private scope, or invoke
	// an external/paid app agent as if it were a portable instruction.
	for _, a := range Agents(owner) {
		if a.Kind != Hosted || !a.Ready() || len(a.Services) == 0 || a.Pay != nil || a.App != nil {
			continue
		}
		item := &Specialist{Slug: a.ID, Kind: "agent", Name: a.Name + " (your agent)", Services: a.Services, Calls: 1, instructions: namedSystem(a.Name, a.Prompt), model: a.Model}
		if item.Available() {
			out["owned/"+a.ID] = item
		}
	}
	return out
}

func WorkflowAgents(owner string) ([]WorkflowAgent, error) {
	c, err := workflowCatalogue()
	if err != nil {
		return nil, err
	}
	var items []WorkflowAgent
	for id, a := range workflowAgents(owner, c) {
		items = append(items, WorkflowAgent{ID: id, Name: a.Name})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].ID == "micro-text" {
			return items[j].ID != "micro-text"
		}
		if items[j].ID == "micro-text" {
			return false
		}
		if items[i].Name == items[j].Name {
			return items[i].ID < items[j].ID
		}
		return items[i].Name < items[j].Name
	})
	return items, nil
}

func workflowFromRecord(r userdb.Record) (Workflow, error) {
	w := Workflow{Ref: "private/" + r.ID}
	w.Name, _ = r.Data["name"].(string)
	w.Description, _ = r.Data["description"].(string)
	w.Example, _ = r.Data["example"].(string)
	value, _ := r.Data["steps"].(string)
	err := json.Unmarshal([]byte(value), &w.Steps)
	return w, err
}

// PreparePrivateWorkflowRestore validates the portable, user-authored part of
// a Studio workflow and makes it safe for a destination account. A workflow
// definition is data, not authority: schedules, run history, grants and agent
// credentials live in other stores and are deliberately not reconstructed.
// Agent references are retained even when the destination does not currently
// have the same agent installed, so the owner can repair the definition in
// Studio; execution still recompiles against the destination's current,
// explicitly scoped catalogue.
func PreparePrivateWorkflowRestore(destination string, exported userdb.ExportCollection) ([]userdb.Record, error) {
	if exported.Namespace != workflowNamespace || exported.Collection != workflowCollection || len(exported.Records) > workflowMaxRecords {
		return nil, errors.New("workflow collection does not match the archive path")
	}
	records, err := userdb.RemapPrivateRecordIDs(workflowNamespace, destination, workflowCollection, exported.Records)
	if err != nil {
		return nil, err
	}
	for i := range records {
		workflow, err := workflowFromRecord(records[i])
		if err != nil {
			return nil, fmt.Errorf("workflow %q has invalid steps", records[i].ID)
		}
		if strings.TrimSpace(workflow.Name) == "" || len(workflow.Name) > 100 || len(workflow.Description) > 400 || len(workflow.Example) > 12000 || len(workflow.Steps) < 1 || len(workflow.Steps) > 5 {
			return nil, fmt.Errorf("workflow %q is outside the supported limits", records[i].ID)
		}
		for _, step := range workflow.Steps {
			if strings.TrimSpace(step.Agent) == "" || len(step.Agent) > 200 || strings.TrimSpace(step.Instruction) == "" || len(step.Instruction) > 2000 {
				return nil, fmt.Errorf("workflow %q has an invalid step", records[i].ID)
			}
		}
		steps, _ := json.Marshal(workflow.Steps)
		// Drop unknown archived fields. Only the fields SaveWorkflow itself
		// writes can become a live definition on the destination.
		records[i].Data = map[string]interface{}{
			"name":        workflow.Name,
			"description": workflow.Description,
			"example":     workflow.Example,
			"steps":       string(steps),
		}
	}
	return records, nil
}

// ValidatePrivateWorkflowRestore applies Studio's product capacity in addition
// to the shared record-store checks. It counts the destination after merging,
// so identical retry records are skipped rather than consuming capacity.
func ValidatePrivateWorkflowRestore(destination string, records []userdb.Record) error {
	return userdb.ValidateRestorePrivateLimit(workflowNamespace, destination, workflowCollection, records, workflowMaxRecords)
}

// RestorePrivateWorkflows repeats Studio's capacity check atomically with the
// merge, after the account-wide import preflight has succeeded.
func RestorePrivateWorkflows(destination string, records []userdb.Record) (int, error) {
	return userdb.RestorePrivateLimit(workflowNamespace, destination, workflowCollection, records, workflowMaxRecords)
}

func templateWorkflow(a *Specialist) Workflow {
	w := Workflow{Ref: "template/" + a.Slug, Name: a.Name, Description: a.Description, Example: a.Example, Template: true}
	for _, step := range a.steps {
		w.Steps = append(w.Steps, WorkflowStep{Agent: "agent/" + step.agent.Slug, Instruction: step.task})
	}
	return w
}

func ListWorkflows(owner string) (own, templates []Workflow, err error) {
	if owner == "" {
		return nil, nil, userdb.ErrAuth
	}
	records, err := userdb.List(workflowNamespace, owner, workflowCollection, "own", nil, "", "", 200)
	if err != nil {
		return nil, nil, err
	}
	for _, r := range records {
		if r.Owner != owner || r.Public {
			continue
		}
		w, e := workflowFromRecord(r)
		if e != nil {
			return nil, nil, e
		}
		own = append(own, w)
	}
	c, err := workflowCatalogue()
	if err != nil {
		return own, nil, err
	}
	for _, a := range c {
		if a.Kind == "workflow" && a.Available() {
			templates = append(templates, templateWorkflow(a))
		}
	}
	sort.Slice(templates, func(i, j int) bool { return templates[i].Name < templates[j].Name })
	return
}

func loadWorkflow(owner, ref string, c Catalogue) (Workflow, error) {
	if owner == "" {
		return Workflow{}, userdb.ErrAuth
	}
	kind, id, ok := strings.Cut(ref, "/")
	if !ok {
		return Workflow{}, userdb.ErrNotFound
	}
	switch kind {
	case "agent":
		if a := c[ref]; a != nil && a.Kind == "agent" && a.Available() {
			return Workflow{Ref: ref, Name: a.Name, Description: a.Description, Example: a.Example, Template: true,
				Steps: []WorkflowStep{{Agent: ref, Instruction: "Complete the supplied request."}}}, nil
		}
	case "template":
		a := c["workflow/"+id]
		if a != nil && a.Available() {
			return templateWorkflow(a), nil
		}
	case "private":
		r, err := userdb.Get(workflowNamespace, owner, workflowCollection, id)
		if err != nil {
			return Workflow{}, err
		}
		if r.Owner == owner && !r.Public {
			return workflowFromRecord(*r)
		}
	}
	return Workflow{}, userdb.ErrNotFound
}

func ReadWorkflow(owner, ref string) (Workflow, error) {
	c, err := workflowCatalogue()
	if err != nil {
		return Workflow{}, err
	}
	return loadWorkflow(owner, ref, c)
}

func compileWorkflow(owner string, w Workflow, c Catalogue) (*Specialist, WorkflowQuote, error) {
	if strings.TrimSpace(w.Name) == "" || len(w.Name) > 100 || len(w.Description) > 400 || len(w.Example) > 12000 || len(w.Steps) < 1 || len(w.Steps) > 5 {
		return nil, WorkflowQuote{}, errors.New("Enter a name and one to five steps, within the displayed limits.")
	}
	agents := workflowAgents(owner, c)
	s := &Specialist{Name: w.Name, Kind: "workflow", Calls: len(w.Steps)}
	type pinnedStep struct {
		Agent, System, Model, Instruction string
		Services                          []string
	}
	pins := []pinnedStep{}
	for _, step := range w.Steps {
		a := agents[step.Agent]
		if a == nil || strings.TrimSpace(step.Instruction) == "" || len(step.Instruction) > 2000 {
			return nil, WorkflowQuote{}, errors.New("Each step requires an available agent and instructions (up to 2,000 bytes).")
		}
		s.steps = append(s.steps, catalogueStep{agent: a, task: step.Instruction})
		pins = append(pins, pinnedStep{step.Agent, a.instructions, a.model, step.Instruction, a.Services})
	}
	data, _ := json.Marshal(struct {
		Name  string
		Steps []pinnedStep
	}{w.Name, pins})
	hash := sha256.Sum256(data)
	credits := 0
	if quota.Metered(quota.OpAgentRun) {
		credits = s.Calls * quota.OperationCost(quota.OpAgentRun)
	}
	return s, WorkflowQuote{Revision: hex.EncodeToString(hash[:]), Credits: credits, Calls: s.Calls}, nil
}

func QuoteWorkflow(owner, ref string) (Workflow, WorkflowQuote, error) {
	c, err := workflowCatalogue()
	if err != nil {
		return Workflow{}, WorkflowQuote{}, err
	}
	w, err := loadWorkflow(owner, ref, c)
	if err != nil {
		return w, WorkflowQuote{}, err
	}
	_, q, err := compileWorkflow(owner, w, c)
	return w, q, err
}

func SaveWorkflow(owner string, w Workflow) (Workflow, error) {
	if owner == "" {
		return Workflow{}, userdb.ErrAuth
	}
	c, err := workflowCatalogue()
	if err != nil {
		return Workflow{}, err
	}
	if _, _, err = compileWorkflow(owner, w, c); err != nil {
		return Workflow{}, err
	}
	body, _ := json.Marshal(w.Steps)
	fields := map[string]any{"name": w.Name, "description": w.Description, "example": w.Example, "steps": string(body)}
	var r *userdb.Record
	if w.Ref == "" {
		records, e := userdb.List(workflowNamespace, owner, workflowCollection, "own", nil, "", "", 200)
		if e != nil {
			return Workflow{}, e
		}
		if len(records) >= workflowMaxRecords {
			return Workflow{}, errors.New("Delete an old workflow before creating another.")
		}
		r, err = userdb.Create(workflowNamespace, owner, workflowCollection, fields, false)
	} else {
		if !strings.HasPrefix(w.Ref, "private/") {
			return Workflow{}, userdb.ErrForbidden
		}
		id := strings.TrimPrefix(w.Ref, "private/")
		old, e := userdb.Get(workflowNamespace, owner, workflowCollection, id)
		if e != nil {
			return Workflow{}, e
		}
		if old.Owner != owner || old.Public {
			return Workflow{}, userdb.ErrForbidden
		}
		r, err = userdb.Update(workflowNamespace, owner, workflowCollection, id, fields, false)
	}
	if err != nil {
		return Workflow{}, err
	}
	return workflowFromRecord(*r)
}

func DeleteWorkflow(owner, ref string) error {
	if !strings.HasPrefix(ref, "private/") {
		return userdb.ErrForbidden
	}
	id := strings.TrimPrefix(ref, "private/")
	r, err := userdb.Get(workflowNamespace, owner, workflowCollection, id)
	if err != nil {
		return err
	}
	if r.Owner != owner || r.Public {
		return userdb.ErrForbidden
	}
	// Cancel future occurrences before retiring the definition. A run already
	// dispatched may finish. A stale event always resolves the definition again.
	if err = events.EditOwned(owner, func(records map[string]*events.Event) error {
		for _, e := range records {
			if e.Kind == WorkflowScheduleKind && e.WorkflowRef == ref {
				e.Paused = true
			}
		}
		return nil
	}); err != nil {
		return err
	}
	return userdb.Delete(workflowNamespace, owner, workflowCollection, id)
}

func ForgetWorkflows(owner string) error {
	_, err := userdb.DeleteOwner(workflowNamespace, owner)
	return err
}

func validWorkflowCaller(owner string) error {
	a, err := auth.GetAccount(owner)
	if err != nil || a.Banned || (!a.Agent && !auth.Trusted(owner)) {
		return errors.New("Verify your account before running workflows.")
	}
	return nil
}

func checkWorkflowQuote(owner string, quote, expected WorkflowQuote) error {
	if quote.Revision != expected.Revision || quote.Credits != expected.Credits || quote.Calls != expected.Calls {
		return errWorkflowChanged
	}
	a, err := auth.GetAccount(owner)
	if err != nil {
		return err
	}
	if quote.Credits > 0 && !a.Admin && !a.Agent && quota.Available(owner) < quote.Credits {
		return errors.New(quota.Shortfall(quote.Credits, quota.Available(owner), owner))
	}
	return nil
}

// QueueWorkflow uses existing durable schedule events. The client-generated
// form idempotency key is a UUID; resubmitting a form cannot enqueue it twice.
func QueueWorkflow(owner, ref, input, key string, expected WorkflowQuote, when time.Time, repeat, zone string) (*events.Event, error) {
	if err := validWorkflowCaller(owner); err != nil {
		return nil, err
	}
	id, err := uuid.Parse(key)
	if err != nil || id.String() != key {
		return nil, errors.New("Invalid run request. Refresh Studio.")
	}
	if strings.TrimSpace(input) == "" || len(input) > 12000 {
		return nil, errors.New("Provide input (up to 12,000 bytes).")
	}
	if repeat != "" && repeat != "daily" && repeat != "weekly" && repeat != "weekdays" {
		return nil, errors.New("Choose a supported repeat interval.")
	}
	if zone == "" || zone == "Local" {
		return nil, errors.New("Invalid timezone.")
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return nil, errors.New("Invalid timezone.")
	}
	requested := when.UTC()
	if when.IsZero() {
		if repeat != "" {
			return nil, errors.New("Choose a start time for a repeating workflow.")
		}
		when = time.Now()
	} else if !when.After(time.Now()) {
		return nil, errors.New("Choose a future time.")
	}
	w, q, err := QuoteWorkflow(owner, ref)
	if err != nil {
		return nil, err
	}
	if err = checkWorkflowQuote(owner, q, expected); err != nil {
		return nil, err
	}
	e := &events.Event{ID: key, Owner: owner, Kind: WorkflowScheduleKind, Title: w.Name, Prompt: input, When: when.In(loc), Zone: zone, Repeat: repeat, Created: time.Now().UTC(), WorkflowRef: ref, WorkflowRevision: q.Revision, WorkflowCredits: q.Credits, WorkflowCalls: q.Calls, WorkflowState: "queued", WorkflowStart: requested}
	err = events.EditOwned(owner, func(records map[string]*events.Event) error {
		if existing := records[key]; existing != nil {
			if existing.Kind != WorkflowScheduleKind || existing.WorkflowRef != ref || existing.WorkflowRevision != q.Revision || existing.Prompt != input || existing.Repeat != repeat || existing.WorkflowCredits != q.Credits || !existing.WorkflowStart.Equal(requested) {
				return errors.New("This run request was already used. Refresh Studio.")
			}
			cp := *existing
			e = &cp
			return nil
		}
		active, total := 0, 0
		for _, r := range records {
			if r.Kind == WorkflowScheduleKind && !r.WorkflowHidden {
				total++
				if !r.Fired && !r.Paused {
					active++
				}
			}
		}
		if total >= 200 {
			return errors.New("Dismiss old workflow runs before creating another.")
		}
		if active >= 50 {
			return errors.New("Cancel an existing workflow schedule before creating another.")
		}
		records[key] = e
		return nil
	})
	if err != nil {
		return nil, err
	}
	return e, nil
}

// Execute a pinned private/template workflow under existing public-tool
// restrictions. Fail closed if a definition, price or account changed.
func runWorkflowSchedule(ctx context.Context, e *events.Event, runner catalogueRunner) (string, error) {
	if err := validWorkflowCaller(e.Owner); err != nil {
		return "", err
	}
	c, err := workflowCatalogue()
	if err != nil {
		return "", err
	}
	w, err := loadWorkflow(e.Owner, e.WorkflowRef, c)
	if err != nil {
		return "", errWorkflowChanged
	}
	s, q, err := compileWorkflow(e.Owner, w, c)
	if err != nil {
		return "", errWorkflowChanged
	}
	if err = checkWorkflowQuote(e.Owner, q, WorkflowQuote{Revision: e.WorkflowRevision, Credits: e.WorkflowCredits, Calls: e.WorkflowCalls}); err != nil {
		return "", err
	}
	result, err := s.run(ctx, e.Owner, e.Prompt, runner)
	if err != nil {
		return "", fmt.Errorf("Workflow stopped after %d of %d steps: %w", len(result.Completed), q.Calls, err)
	}
	return result.Result, nil
}

// MarkWorkflowRunning records the attempted occurrence before any model call.
// The existing execution receipt guards replay on interrupted delivery.
func markWorkflowRunning(e *events.Event, due time.Time) error {
	return events.EditOwned(e.Owner, func(records map[string]*events.Event) error {
		current := records[e.ID]
		if current == nil || current.Kind != WorkflowScheduleKind || current.Paused || current.Sequence != e.Sequence {
			return errors.New("Workflow was canceled.")
		}
		current.WorkflowState = "running"
		current.WorkflowLastRun = due
		return nil
	})
}

func pauseChangedWorkflow(e *events.Event) {
	if e.Repeat == "" {
		return
	}
	if err := events.EditOwned(e.Owner, func(records map[string]*events.Event) error {
		if current := records[e.ID]; current != nil && current.Kind == WorkflowScheduleKind && current.Sequence == e.Sequence {
			current.Paused = true
		}
		return nil
	}); err != nil {
		app.Log("workflow", "pause outdated workflow: %v", err)
	}
}

// RecordWorkflowDelivery is called after the existing Inbox delivery boundary.
// It never executes or retries a workflow. Non-workflow schedules are ignored.
func RecordWorkflowDelivery(owner, id, revision string, due time.Time, runErr, deliveryErr error) {
	found := false
	for _, e := range events.List(owner) {
		if e.ID == id && e.Kind == WorkflowScheduleKind {
			found = true
			break
		}
	}
	if !found {
		return
	}
	if err := events.EditOwned(owner, func(records map[string]*events.Event) error {
		e := records[id]
		if e == nil || e.Kind != WorkflowScheduleKind || fmt.Sprint(e.Sequence) != revision {
			return nil
		}
		if !e.WorkflowLastRun.IsZero() && !due.IsZero() && due.Before(e.WorkflowLastRun) {
			return nil
		}
		e.WorkflowLastRun = due
		switch {
		case deliveryErr != nil:
			e.WorkflowState = "delivery failed"
		case runErr != nil:
			e.WorkflowState = "failed"
		default:
			e.WorkflowState = "delivered"
		}
		return nil
	}); err != nil {
		app.Log("workflow", "record delivery: %v", err)
	}
}
