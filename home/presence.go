package home

import (
	"fmt"
	"html"
	"strings"
	"time"

	"mu/internal/auth"
	"mu/internal/thread"
	"mu/service/events"
	"mu/service/tasks"
)

// Home uses account-local facts only. Opening it should never run a model,
// contact a calendar provider or create a conversation.
func presence(acc *auth.Account, now time.Time) string {
	line, question := personalUpdate(acc, now)
	return `<button type="button" class="home-presence" data-ask-update="` + html.EscapeString(question) + `" aria-haspopup="dialog" aria-controls="micro-chat" aria-expanded="false">` + html.EscapeString(line) + `</button>`
}

func personalUpdate(acc *auth.Account, now time.Time) (string, string) {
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
	recent, _ := tasks.WorkItems(acc.ID, func(t *tasks.Task) bool {
		return !t.Archived && t.Assignee != tasks.Me && !t.Updated.After(now) && now.Sub(t.Updated) < 12*time.Hour && (t.Status == tasks.StatusBlocked || t.Status == tasks.StatusFailed || t.Status == tasks.StatusDone)
	})
	var latest *tasks.Task
	for _, t := range recent {
		if t.Status == tasks.StatusBlocked {
			return greeting + "A task is waiting for your input.", "Which task needs my input and what decision do I need to make?"
		}
		if latest == nil || t.Updated.After(latest.Updated) {
			latest = t
		}
	}
	if latest != nil && latest.Status == tasks.StatusFailed {
		return greeting + "A task failed. Shall we look into it?", "Check my latest failed task and explain what went wrong."
	}
	unread := len(thread.UnreadInbox(acc.ID))
	if unread > 0 {
		count := fmt.Sprintf("%d unread conversations", unread)
		if unread == 1 {
			count = "one unread conversation"
		}
		return greeting + "You have " + count + " in your inbox.", "Summarise my unread inbox conversations. Which need a reply?"
	}
	if latest != nil {
		return greeting + "A task finished recently. Want the highlights?", "Summarise my most recently completed task."
	}
	return greeting + "What would you like to get done?", "Help me plan the rest of my day."
}

// AssistantUpdate reconstructs the current Home signal without sending page
// text, location, names or conversation bodies from the browser.
func AssistantUpdate(owner string, now time.Time) string {
	line, _ := personalUpdate(&auth.Account{ID: owner}, now)
	return line
}
