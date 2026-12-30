package tasks

import (
	"errors"
	"strings"
	"time"

	"mu/internal/group"
)

// AssignGroup keeps ownership with the group even when a member leaves.
func AssignGroup(id, actor, title, target string) (*Task, error) {
	g, err := group.Read(id, actor)
	if err != nil || g.Encrypted {
		return nil, errors.New("shared work unavailable")
	}
	title = strings.TrimSpace(title)
	if title == "" || len(title) > 8000 {
		return nil, errors.New("enter a task up to 8000 bytes")
	}
	scope := group.Scope(id)
	if member, ok := strings.CutPrefix(target, "member:"); ok && g.Members[member] != "" {
		return createTask(scope, "", "", title, "", Me, time.Time{}, actor, member)
	}
	agentID, ok := strings.CutPrefix(target, "agent:")
	if !ok || !group.AllowedAI(g, actor) {
		return nil, errors.New("choose a permitted assignee")
	}
	t, err := createTask(scope, "", agentID, title, "", Agent, time.Time{}, actor, "")
	if err != nil {
		return nil, err
	}
	if err = Run(scope, t.ID); err != nil {
		return t, err
	}
	return Get(scope, t.ID)
}

func CompleteGroup(id, actor, taskID, result string) error {
	runMu.Lock()
	defer runMu.Unlock()
	g, err := group.Read(id, actor)
	if err != nil || g.Encrypted {
		return errors.New("shared work unavailable")
	}
	scope := group.Scope(id)
	t, err := Get(scope, taskID)
	if err != nil || t.AssignedBy == "" || t.Member == "" || t.Status != StatusTodo || (actor != t.Member && !group.Admin(id, actor)) {
		return errors.New("only the assignee or a group admin can complete this task")
	}
	_, err = update(scope, t.ID, "", "", StatusDone, "", strings.TrimSpace(result), nil)
	return err
}
