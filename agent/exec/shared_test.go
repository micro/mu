package exec

import (
	"mu/agent"
	"mu/internal/group"
	"mu/service/tasks"
	"testing"
)

func TestGroupTaskActor(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	g, err := group.Create("assignment-owner", "Group", false)
	if err != nil {
		t.Fatal(err)
	}
	defer group.Change(g.ID, g.Owner, "delete", "", "")
	scope := group.Scope(g.ID)
	defer tasks.DeleteAll(scope)
	member := "assignment-member"
	if err = group.Change(g.ID, g.Owner, "invite", member, ""); err != nil {
		t.Fatal(err)
	}
	if err = group.Change(g.ID, member, "accept", "", ""); err != nil {
		t.Fatal(err)
	}
	for _, revoked := range []bool{false, true} {
		task, err := tasks.AssignGroup(g.ID, member, "Check weather", "agent:")
		if err != nil {
			t.Fatal(err)
		}
		if revoked {
			if err = group.Change(g.ID, g.Owner, "remove", member, ""); err != nil {
				t.Fatal(err)
			}
		}
		called := false
		runWithQuery(request{Kind: tasks.Kind, ID: task.ID, Account: scope, Prompt: task.Title}, func(owner, prompt string, opts agent.QueryOpts) (string, error) {
			called = true
			if opts.GroupActor != member || owner != scope {
				t.Error("lost group scope")
			}
			return `{"status":"done","summary":"Checked","evidence":["Forecast"]}`, nil
		})
		got, err := tasks.Get(scope, task.ID)
		if err != nil || called == revoked || got.AssignedBy != member || revoked && got.Status != tasks.StatusBlocked || !revoked && got.Status != tasks.StatusDone {
			t.Fatalf("revoked %v called %v task %+v err %v", revoked, called, got, err)
		}
	}
}
