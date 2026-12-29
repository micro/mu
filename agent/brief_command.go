package agent

import (
	"encoding/json"
	"regexp"
	"strings"
	"time"

	"mu/agent/brief"
	"mu/internal/api"
	"mu/internal/app"
	"mu/service/tasks"
)

// The editorial brief and personal schedule outputs have different owners and grants.
type savedBrief struct {
	Available bool   `json:"available"`
	Day       string `json:"day,omitempty"`
	Text      string `json:"text"`
}

func worldBrief() savedBrief {
	e, ok := brief.Latest()
	if !ok {
		return savedBrief{Text: "Today's world brief isn't available yet."}
	}
	return savedBrief{true, e.Day, e.Text}
}

func personalBrief(owner string) savedBrief {
	if schedule := Brief(owner); schedule != nil {
		for _, t := range tasks.Occurrences(owner, schedule.ID) {
			o := t.Occurrence
			if o == nil || o.Execution != "completed" || o.State != "done" || o.Failure != "" || strings.TrimSpace(t.Result) == "" {
				continue
			}
			at := t.Due
			if loc, err := time.LoadLocation(schedule.Zone); err == nil {
				at = at.In(loc)
			}
			return savedBrief{true, at.Format("2006-01-02"), t.Result}
		}
	}
	return savedBrief{Text: "I couldn't find a completed morning brief in your scheduled work."}
}

func briefOperations() []api.Operation {
	return []api.Operation{
		{Workspace: true, Name: "home_brief", Description: "Read the latest saved world brief shown on Home today. For the latest brief use this instead of news headlines. If unavailable, say so.", Handle: func(_ string, _ json.RawMessage) (any, error) { return worldBrief(), nil }},
		{Workspace: true, Name: "work_brief", Description: "Read the most recent completed personal morning brief from your scheduled Work. Check its date.", Handle: func(owner string, _ json.RawMessage) (any, error) { return personalBrief(owner), nil }},
	}
}

// Match only a complete retrieval request. Follow-ups, instructions to send
// elsewhere and requests to create or analyse material stay with the model.
var briefRequest = regexp.MustCompile(`^(?:please )?(?:(?:can|could|would) you )?(?:please )?(?:(?:show me|give me|send me|read me|read|show|get|fetch|open|what is|what's|can i (?:get|have|see)) )?(?:the |my )?(?:latest |today's |todays |current )?(?:(world|daily|morning) )?brief(?:ing)?(?: please)?$`)

func briefCommand(owner, prompt string, opts QueryOpts) (string, bool) {
	if len(prompt) > 180 || owner == "" || strings.HasPrefix(owner, "group:") || !defaultMicroChat(opts) || opts.NoTools || opts.anonymousTools || opts.demo || len(opts.Context.Messages) > 0 || opts.Extra != "" {
		return "", false
	}
	q := strings.Join(strings.Fields(strings.ReplaceAll(strings.ToLower(prompt), "’", "'")), " ")
	m := briefRequest.FindStringSubmatch(strings.TrimRight(q, ".?!"))
	if m == nil {
		return "", false
	}
	start := time.Now()
	name := "home_brief"
	var b savedBrief
	if m[1] == "morning" {
		name = "work_brief"
		b = personalBrief(owner)
	} else {
		b = worldBrief()
	}
	app.Log("timing", "phase=direct_read name=%s duration_ms=%.3f available=%t", name, float64(time.Since(start))/float64(time.Millisecond), b.Available)
	if !b.Available {
		return b.Text, true
	}
	label := "World brief"
	if m[1] == "morning" {
		label = "Morning brief"
	}
	return label + " · " + b.Day + "\n\n" + b.Text, true
}
