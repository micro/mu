package home

import (
	"strings"
	"testing"
	"time"

	"mu/internal/auth"
	"mu/service/events"
	"mu/service/tasks"
)

func TestHomePresence(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	now := time.Now().UTC().Add(24 * time.Hour).Truncate(24 * time.Hour).Add(9 * time.Hour)
	acc := &auth.Account{ID: "presence-test", Name: "Asim Aslam"}
	defer events.DeleteAll(acc.ID)
	if _, err := events.Create(acc.ID, "Private appointment", now.Add(45*time.Minute), ""); err != nil {
		t.Fatal(err)
	}
	if line, question := personalUpdate(acc, now); line != "Good morning, Asim. Your next event starts at 09:45." || !strings.Contains(question, "calendar") {
		t.Fatal(line, question)
	}
	if body := presence(acc, now); strings.Contains(body, "home-sender") || !strings.Contains(body, `>Good morning, Asim.`) || !strings.Contains(body, `data-ask-update="`) {
		t.Fatal(body)
	}
	other := &auth.Account{ID: "other-presence-test", Name: "<test>"}
	if body := presence(other, now); strings.Contains(body, "09:45") || strings.Contains(body, "<test>") || !strings.Contains(body, "&lt;test&gt;") {
		t.Fatal(body)
	}
	if line, _ := personalUpdate(acc, now.Add(time.Hour)); strings.Contains(line, "09:45") {
		t.Fatal(line)
	}
}

func TestHomeSkipsRoutineCompletions(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	acc := &auth.Account{ID: "home-completion-test", Name: "Asim"}
	defer tasks.DeleteAll(acc.ID)
	task, err := tasks.Create(acc.ID, "Review", "", tasks.Agent, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tasks.Update(acc.ID, task.ID, "", "", tasks.StatusDone, "", "Reviewed"); err != nil {
		t.Fatal(err)
	}
	if _, err = tasks.RecordOccurrence(acc.ID, "Morning brief", time.Now(), tasks.Occurrence{Schedule: "brief", Key: "brief-run", State: "done"}, "Brief"); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	line, question := personalUpdate(acc, now)
	if !strings.HasSuffix(line, ", Asim.") || question != "" || strings.Contains(AssistantUpdate(acc.ID, now), "task") {
		t.Fatal(line, question)
	}
	if _, err = tasks.Update(acc.ID, task.ID, "", "", tasks.StatusBlocked, "", "Needs approval"); err != nil {
		t.Fatal(err)
	}
	if line, _ := personalUpdate(acc, time.Now()); !strings.Contains(line, "“Review” is waiting for your input") {
		t.Fatal(line)
	}
	if signal := AssistantUpdate(acc.ID, time.Now()); !strings.Contains(signal, task.ID) || strings.Contains(signal, "Review") {
		t.Fatal(signal)
	}
	if _, err = tasks.Update(acc.ID, task.ID, "", "", tasks.StatusFailed, "", "failed"); err != nil {
		t.Fatal(err)
	}
	if line, _ := personalUpdate(acc, time.Now()); !strings.Contains(line, "“Review” failed.") {
		t.Fatal(line)
	}
	if line, question := personalUpdate(acc, time.Now().Add(13*time.Hour)); strings.Contains(line, "Review") || question != "" {
		t.Fatal(line, question)
	}
}
