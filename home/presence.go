package home

import (
	"fmt"
	"html"
	"strings"
	"time"

	"mu/inbox"
	"mu/internal/auth"
	"mu/service/events"
	"mu/service/tasks"
)

// Home uses account-local facts only. Opening it should never run a model,
// contact a calendar provider or create a conversation.
func presence(acc *auth.Account, now time.Time) string {
	line, question := personalUpdate(acc, now)
	return `<button type="button" class="home-presence" data-ask-update="` + html.EscapeString(question) + `" aria-controls="command-input">` + html.EscapeString(line) + `</button>`
}

func personalUpdate(acc *auth.Account, now time.Time) (string, string) {
	return homeSignal(acc, now, false)
}

func homeSignal(acc *auth.Account, now time.Time, forAssistant bool) (string, string) {
	greeting := "Good morning"
	if now.Hour() >= 18 || now.Hour() < 5 {
		greeting = "Good evening"
	} else if now.Hour() >= 12 {
		greeting = "Good afternoon"
	}
	if words := strings.Fields(acc.Name); len(words) > 0 && len([]rune(words[0])) <= 24 && !strings.Contains(words[0], "@") {
		greeting += ", " + words[0]
	}
	greeting += ". "
	var next time.Time
	consider := func(start time.Time) {
		if start.After(now) && start.Sub(now) <= 2*time.Hour && (next.IsZero() || start.Before(next)) {
			next = start
		}
	}
	for _, e := range events.Upcoming(acc.ID) {
		if e.Kind == "" && e.Prompt == "" {
			consider(e.When)
		}
	}
	if events.OverviewFresh(acc.ID) {
		for _, e := range events.CachedOverview(acc.ID) {
			if !e.AllDay {
				consider(e.Start)
			}
		}
	}
	if !next.IsZero() {
		return greeting + "Your next event starts at " + next.In(now.Location()).Format("15:04") + ".", "What's next on my calendar and what should I prepare?"
	}
	// Routine completions already appear in Work history and the brief link.
	recent, _ := tasks.WorkItems(acc.ID, func(t *tasks.Task) bool {
		return !t.Archived && t.Assignee != tasks.Me && !t.Updated.After(now) && now.Sub(t.Updated) < 12*time.Hour && (t.Status == tasks.StatusBlocked || t.Status == tasks.StatusFailed)
	})
	var attention *tasks.Task
	for _, t := range recent {
		if attention == nil || (t.Status == tasks.StatusBlocked && attention.Status != tasks.StatusBlocked) ||
			(t.Status == attention.Status && t.Updated.After(attention.Updated)) {
			attention = t
		}
	}
	if attention != nil {
		label := []rune(strings.Join(strings.Fields(attention.Title), " "))
		if len(label) > 55 {
			label = append(label[:54], '…')
		}
		name := fmt.Sprintf("“%s”", string(label))
		// Keep task text out of the model instructions and the editable prompt.
		if forAssistant {
			return fmt.Sprintf("Home task ID %s, status %s. For questions about this task, read that record. If unavailable, say so.", attention.ID, attention.Status), ""
		}
		if attention.Status == tasks.StatusBlocked {
			return greeting + name + " is waiting for your input.", "What decision does the task on Home need from me?"
		}
		return greeting + name + " failed.", "What went wrong with the failed task on Home?"
	}
	unread := len(inbox.UnreadRows(acc.ID))
	if unread > 0 {
		count := fmt.Sprintf("%d unread conversations", unread)
		if unread == 1 {
			count = "one unread conversation"
		}
		return greeting + "You have " + count + " in your inbox.", "Summarise my unread inbox conversations. Which need a reply?"
	}
	return strings.TrimSpace(greeting), ""
}

// AssistantUpdate reconstructs the current Home signal without sending page
// text, location, names or conversation bodies from the browser.
func AssistantUpdate(owner string, now time.Time) string {
	line, _ := homeSignal(&auth.Account{ID: owner}, now, true)
	return line
}
