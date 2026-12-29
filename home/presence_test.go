package home

import (
	"strings"
	"testing"
	"time"

	"mu/internal/auth"
	"mu/service/events"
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
	if body := presence(acc, now); !strings.Contains(body, `<span class="home-sender">Micro</span><span>Good morning, Asim.`) || !strings.Contains(body, `data-ask-update="`) {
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
