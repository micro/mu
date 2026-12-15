package agent

import (
	"context"
	"fmt"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/service"
	"mu/service/blog"
	"mu/service/events"
	"strings"
	"time"
)

func scheduledAdvance(kind string) events.Advance {
	minutes := 0
	switch kind {
	case "brief":
		minutes = 10
	case "checkin", "moment":
		minutes = 1
	case "research":
		minutes = 15
	}
	if minutes == 0 {
		return events.Advance{}
	}
	return events.Advance{Minutes: minutes, Recipient: "agent"}
}

// Match only the old built-in labels. A custom reminder can have the same title.
func renamedUpdate(e *events.Event) string {
	switch {
	case e.Kind == "brief" && strings.EqualFold(e.Title, "Morning brief"):
		return "Morning Update"
	case e.Kind == "research" && e.Title == "Evening Digest":
		return "Evening Update"
	}
	return ""
}

func configureScheduledAdvances() {
	for _, acc := range auth.AllAccounts() {
		needed := false
		for _, e := range events.List(acc.ID) {
			if renamedUpdate(e) != "" || (e.Kind == "moment" && e.Title == "Take a moment") || (e.Kind == "research" && e.Title != "Evening Update") || (e.Advance.Minutes == 0 && scheduledAdvance(e.Kind).Minutes > 0) {
				needed = true
				break
			}
		}
		if !needed {
			continue
		}
		if err := events.EditOwned(acc.ID, func(records map[string]*events.Event) error {
			for _, e := range records {
				if title := renamedUpdate(e); title != "" {
					e.Title = title
					e.Sequence++ // Retire prepared messages with the previous subject.
				}
				if e.Kind == "moment" && e.Title == "Take a moment" {
					e.Title = "Take a break"
					e.Sequence++ // Retire prepared messages carrying the old title.
				}
				if e.Kind == "research" && e.Title != "Evening Update" {
					e.Title = "Evening Update"
					topic := ""
					for _, t := range blog.Topics() {
						if strings.EqualFold(strings.TrimSpace(e.Prompt), t) {
							topic = t
						}
					}
					e.Prompt = topic
					e.Sequence++ // Invalidate any prepared reading from the old job.
				}
				if e.Advance.Minutes == 0 {
					e.Advance = scheduledAdvance(e.Kind)
				}
			}
			return nil
		}); err != nil {
			app.Log("agent", "configure scheduled preparation: %v", err)
		}
	}
}

// ScheduledCurrent checks ownership and revision again before releasing a result.
func ScheduledCurrent(owner, id, revision string) bool {
	acc, err := auth.GetAccount(owner)
	if err != nil || acc.Banned {
		return false
	}
	for _, e := range events.List(owner) {
		if e.ID == id {
			return !e.Paused && fmt.Sprint(e.Sequence) == revision && (e.Kind != "research" || auth.Plan(owner) == "pro") && (e.Kind != "brief" || briefEntitled(owner))
		}
	}
	return false
}

// PrepareScheduled only permits read-only tools for custom advance preparation.
func PrepareScheduled(owner, id, revision string, due time.Time) (bool, string, error) {
	handled, answer, err := RunScheduled(owner, id, revision, due)
	if handled || err != nil {
		return handled, answer, err
	}
	if !ScheduledCurrent(owner, id, revision) {
		return true, "", nil
	}
	for _, e := range events.List(owner) {
		if e.ID != id {
			continue
		}
		var allowed []string
		for _, spec := range service.Specs() {
			for method, ep := range spec.Endpoints {
				if !ep.Writes && !ep.Destructive {
					allowed = append(allowed, spec.Tool(method))
				}
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		answer, err := QueryWithOpts(owner, e.Prompt, QueryOpts{RunContext: ctx, RawReply: true, Tools: allowed, NoTools: len(allowed) == 0, System: "Prepare the requested reading or report for delivery at " + due.Format(time.RFC3339) + ". Only gather information and draft the result. Do not send messages or change records. Explain any requested action that cannot be performed during preparation."})
		return true, answer, err
	}
	return true, "", nil
}
