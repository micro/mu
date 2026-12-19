package agent

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"mu/internal/auth"
	"mu/internal/service"
	"mu/internal/userdb"
	"mu/service/events"
	"mu/service/web"
)

func TestPreparePrivateWorkflowRestoreRejectsInvalidDefinitions(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	now := time.Now().UTC()
	record := userdb.Record{ID: "portable", Owner: "source", Public: true, Created: now, Updated: now, Data: map[string]interface{}{
		"name": "Personal brief", "description": "Prepare the day", "example": "Notes",
		"steps": `[{"agent":"micro-text","instruction":"Extract priorities"}]`, "unknown": "discard me",
	}}
	restored, err := PreparePrivateWorkflowRestore("destination", userdb.ExportCollection{Namespace: workflowNamespace, Collection: workflowCollection, Records: []userdb.Record{record}})
	if err != nil || len(restored) != 1 {
		t.Fatalf("prepare = %+v, %v", restored, err)
	}
	if restored[0].Data["unknown"] != nil || restored[0].Data["name"] != "Personal brief" {
		t.Fatalf("unexpected restored fields: %+v", restored[0].Data)
	}

	invalid := record
	invalid.ID = "invalid"
	invalid.Data = map[string]interface{}{"name": "Personal brief", "steps": `[{"agent":"micro-text","instruction":""}]`}
	if _, err := PreparePrivateWorkflowRestore("destination", userdb.ExportCollection{Namespace: workflowNamespace, Collection: workflowCollection, Records: []userdb.Record{invalid}}); err == nil {
		t.Fatal("invalid workflow accepted")
	}
	if _, err := PreparePrivateWorkflowRestore("destination", userdb.ExportCollection{Namespace: "apps/fake", Collection: workflowCollection, Records: []userdb.Record{record}}); err == nil {
		t.Fatal("mismatched collection accepted")
	}
}

func TestWorkflowCreateRunScheduleAndOwnership(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("MU_CATALOGUE_DIR", "")
	const owner, other = "workflow-test-owner", "workflow-test-other"
	for _, id := range []string{owner, other} {
		auth.SetAccountForTest(&auth.Account{ID: id, Approved: true, Admin: true})
		defer auth.RemoveAccountForTest(id)
		defer events.DeleteAll(id)
	}
	w, err := SaveWorkflow(owner, Workflow{Name: "Personal brief", Example: "Notes", Steps: []WorkflowStep{{"micro-text", "Extract priorities"}, {"micro-text", "Organize by time"}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = ReadWorkflow(other, w.Ref); err == nil {
		t.Fatal("foreign workflow visible")
	}
	if _, err = SaveWorkflow(other, w); err == nil {
		t.Fatal("foreign workflow edited")
	}
	if err = DeleteWorkflow(other, w.Ref); err == nil {
		t.Fatal("foreign workflow deleted")
	}
	_, q, err := QuoteWorkflow(owner, w.Ref)
	if err != nil || q.Calls != 2 || q.Revision == "" {
		t.Fatal(q, err)
	}
	key := uuid.NewString()
	when := time.Now().Add(time.Hour).Truncate(time.Minute)
	run, err := QueueWorkflow(owner, w.Ref, "Original input", key, q, when, "daily", "Europe/London")
	if err != nil || run.Kind != WorkflowScheduleKind || run.Repeat != "daily" || run.Zone != "Europe/London" {
		t.Fatal(run, err)
	}
	replay, err := QueueWorkflow(owner, w.Ref, "Original input", key, q, when, "daily", "Europe/London")
	if err != nil || replay.ID != run.ID || len(events.List(owner)) != 1 {
		t.Fatal("duplicate run request", replay, err)
	}
	if _, err = QueueWorkflow(owner, w.Ref, "Original input", key, q, when.Add(time.Hour), "daily", "Europe/London"); err == nil {
		t.Fatal("idempotency key accepted different time")
	}
	if _, err = QueueWorkflow(other, w.Ref, "Original input", uuid.NewString(), q, time.Time{}, "", "UTC"); err == nil {
		t.Fatal("queued foreign workflow")
	}
	calls := 0
	result, err := runWorkflowSchedule(t.Context(), run, func(account, input string, o QueryOpts) (string, error) {
		calls++
		if account != owner || !o.Public || !o.anonymousTools || !o.NoTools || !strings.Contains(input, "Original input") {
			t.Fatalf("scope or input lost: %s %+v", input, o)
		}
		if calls == 1 {
			if !strings.Contains(o.System, "Extract priorities") {
				t.Fatal(o.System)
			}
			return "First result", nil
		}
		if !strings.Contains(input, "First result") || !strings.Contains(o.System, "Organize by time") {
			t.Fatal(input, o.System)
		}
		return "Final result", nil
	})
	if err != nil || result != "Final result" || calls != 2 {
		t.Fatal(result, err, calls)
	}
	RecordWorkflowDelivery(owner, run.ID, "0", when, nil, nil)
	if got := events.List(owner)[0]; got.WorkflowState != "delivered" {
		t.Fatal(got)
	}
	w.Steps[1].Instruction = "Changed"
	if _, err = SaveWorkflow(owner, w); err != nil {
		t.Fatal(err)
	}
	if _, err = runWorkflowSchedule(t.Context(), run, func(string, string, QueryOpts) (string, error) { t.Fatal("stale definition ran"); return "", nil }); !errors.Is(err, errWorkflowChanged) {
		t.Fatal(err)
	}
	if _, err = QueueWorkflow(owner, w.Ref, "Original input", uuid.NewString(), q, time.Time{}, "", "UTC"); !errors.Is(err, errWorkflowChanged) {
		t.Fatal(err)
	}
	// The real scheduled path refuses stale definitions before touching a model,
	// and pauses recurring work. A new explicit approval is needed.
	handled, _, err := RunScheduled(owner, run.ID, "0", when)
	if !handled || !errors.Is(err, errWorkflowChanged) || !events.List(owner)[0].Paused {
		t.Fatal(handled, err)
	}
	if err = DeleteWorkflow(owner, w.Ref); err != nil {
		t.Fatal(err)
	}
	own, _, err := ListWorkflows(owner)
	if err != nil || len(own) != 0 {
		t.Fatal(own, err)
	}
}

func TestWorkflowStopsOnFailedStepAndRejectsUnknownAgent(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("MU_CATALOGUE_DIR", "")
	const owner = "workflow-failure-owner"
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true, Admin: true})
	defer auth.RemoveAccountForTest(owner)
	defer events.DeleteAll(owner)
	if _, err := SaveWorkflow(owner, Workflow{Name: "Bad", Steps: []WorkflowStep{{"agent/private-mail", "Read"}}}); err == nil {
		t.Fatal("unknown scope accepted")
	}
	w, err := SaveWorkflow(owner, Workflow{Name: "Steps", Steps: []WorkflowStep{{"micro-text", "First"}, {"micro-text", "Second"}}})
	if err != nil {
		t.Fatal(err)
	}
	_, q, err := QuoteWorkflow(owner, w.Ref)
	if err != nil {
		t.Fatal(err)
	}
	run, err := QueueWorkflow(owner, w.Ref, "Input", uuid.NewString(), q, time.Time{}, "", "UTC")
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	_, err = runWorkflowSchedule(t.Context(), run, func(string, string, QueryOpts) (string, error) { calls++; return "", errors.New("fixture failure") })
	if err == nil || calls != 1 {
		t.Fatal(err, calls)
	}
	if err = ForgetWorkflows(owner); err != nil {
		t.Fatal(err)
	}
	if _, err = ReadWorkflow(owner, w.Ref); err == nil {
		t.Fatal("workflow data retained")
	}
}

func TestWorkflowOwnedAgentScope(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("MU_CATALOGUE_DIR", "")
	const owner, other = "owned-workflow-test", "other-workflow-test"
	for _, id := range []string{owner, other} {
		auth.SetAccountForTest(&auth.Account{ID: id, Approved: true, Admin: true})
		defer auth.RemoveAccountForTest(id)
	}
	if _, ok := service.SpecFor(web.Spec.Name); !ok {
		if err := service.Register(web.Spec); err != nil {
			t.Fatal(err)
		}
	}
	a, _, err := CreateAgent(owner, "Research", Hosted, "Research from public sources", "", []string{"web"}, false)
	if err != nil {
		t.Fatal(err)
	}
	unrestricted, _, err := CreateAgent(owner, "Unrestricted", Hosted, "Do anything", "", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	w := Workflow{Name: "Research task", Steps: []WorkflowStep{{Agent: "owned/" + a.ID, Instruction: "Find a source"}}}
	c, err := workflowCatalogue()
	if err != nil {
		t.Fatal(err)
	}
	runnable, _, err := compileWorkflow(owner, w, c)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = compileWorkflow(other, w, c); err == nil {
		t.Fatal("foreign agent accepted")
	}
	w.Steps[0].Agent = "owned/" + unrestricted.ID
	if _, _, err = compileWorkflow(owner, w, c); err == nil {
		t.Fatal("unrestricted agent accepted")
	}
	_, err = runnable.run(t.Context(), owner, "Research topic", func(id, input string, o QueryOpts) (string, error) {
		if id != owner || !o.Public || !o.anonymousTools || o.NoTools || len(o.Tools) != 1 || o.Tools[0] != "web" || !strings.Contains(o.System, "Research from public sources") {
			t.Fatalf("unexpected scope: %+v", o)
		}
		return "Result", nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
