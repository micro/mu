// Package studio commissions one private prototype on the system Events clock.
package studio

import (
	"context"
	"fmt"
	"strings"
	"time"

	"mu/agent/schedule"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/model"
	"mu/internal/settings"
	"mu/service/apps"
	"mu/service/browser"
	"mu/service/events"
)

const Kind = "studio_pilot"

func Definition() schedule.System {
	return schedule.System{Owner: auth.MicroID, ID: "system-studio-pilot", Kind: Kind, Title: "Studio prototype", Minute: 45}
}

func Enabled() bool { return settings.Get("STUDIO_AGENT") == "pilot" }

func Load() {
	if Enabled() {
		if err := Definition().EnsureHourly(time.Now()); err != nil {
			app.Log("studio", "pilot schedule: %v", err)
		}
	}
}

type opportunity struct {
	title  string
	number int
	brief  string
	terms  []string
	tests  []browser.Calculation
}

// Bounded slices of micro/xyz#27. Each need has a test independent of the
// builder. A calculator can work offline without user data or service grants.
var backlog = []opportunity{
	{"Leave Now", 23, "Help someone get to an appointment on time. Inputs in order: arrival time (24-hour HH:MM), travel minutes and buffer minutes. Show departure as HH:MM, adding ' (previous day)' when necessary. Accept 0–720 minutes per field. Explain this is a manual estimate.", []string{"leave now", "departure time", "when to leave", "leave by"}, []browser.Calculation{
		{Inputs: []string{"09:00", "35", "10"}, Expected: "08:15"},
		{Inputs: []string{"00:10", "30", "5"}, Expected: "23:35 (previous day)"},
		{Inputs: []string{"12:00", "0", "0"}, Expected: "12:00"},
	}},
	{"Currency Converter", 71, "Help a traveller convert a price offline. Inputs in order: amount and exchange rate (destination units per source unit). Multiply and show the number alone to two decimal places. Make it clear the rate is entered manually.", []string{"currency converter", "currency conversion", "exchange rate"}, []browser.Calculation{
		{Inputs: []string{"12", "1.25"}, Expected: "15.00"},
		{Inputs: []string{"0", "2"}, Expected: "0.00"},
	}},
	{"Household Budget", 78, "Help a household see what's left this month. Inputs in order: income, fixed costs and other spending. Show the remainder as a number to two decimal places, including negative balances.", []string{"household budget", "monthly budget", "budget planner"}, []browser.Calculation{
		{Inputs: []string{"1200", "650", "30.5"}, Expected: "519.50"},
		{Inputs: []string{"100", "80", "35"}, Expected: "-15.00"},
	}},
}

func matches(text string, terms []string) bool {
	text = strings.ToLower(strings.ReplaceAll(text, "-", " "))
	for _, term := range terms {
		if strings.Contains(text, term) {
			return true
		}
	}
	return false
}

// Rank by open requests, breaking ties in roadmap order. Only the count is
// retained. Public posts cannot inject instructions into either model call.
func choose(needs, names []string) (opportunity, int) {
	var pick opportunity
	best := -1
next:
	for _, candidate := range backlog {
		for _, name := range names {
			if matches(name, candidate.terms) {
				continue next
			}
		}
		count := 0
		for _, need := range needs {
			if matches(need, candidate.terms) {
				count++
			}
		}
		if count > best {
			pick, best = candidate, count
		}
	}
	return pick, best
}

func RunSchedule(e *events.Event, revision string, due time.Time) {
	if !Enabled() || !Definition().Due(e, revision, due) {
		return
	}
	if err := tick(); err != nil {
		app.Log("studio", "pilot: %v", err)
	}
}

func tick() error {
	if c, err := apps.StudioCommission(); err != nil || c != nil {
		return err
	}
	needs, err := apps.PublicAppNeeds()
	if err != nil {
		return err
	}
	pick, count := choose(needs, apps.PublicAppNames())
	if count < 0 {
		return nil
	}
	if !model.Configured() || !browser.Configured() {
		return fmt.Errorf("a configured model and local Chromium are required")
	}
	// Check the sandbox before authorizing any inference.
	if issues, err := browser.CheckPreview(context.Background(), "<button>Ready</button>"); err != nil || len(issues) > 0 {
		return fmt.Errorf("offline browser unavailable")
	}
	return commission(pick, count, model.Ask, browser.CheckCalculator)
}

const instructions = `Build one original, accessible, mobile-first utility. Return a complete HTML document only, with inline CSS and JavaScript. No network, external resources, SDK, storage, navigation or user accounts. Use labelled inputs in the specified order, a visible button type="button" id="calculate" and a visible output id="result". Compute synchronously on click. Include keyboard support, reject invalid values and allow recalculation. Put explanatory text outside the result. Fit 320px without horizontal scrolling.`

func commission(pick opportunity, count int, ask func(*model.Prompt) (string, error), check func(context.Context, string, []browser.Calculation) ([]string, error)) error {
	if !Enabled() {
		return nil
	}
	c := apps.Commission{Title: pick.title, Issue: pick.number, Brief: pick.brief, Requests: count, Started: time.Now().UTC()}
	if ok, err := apps.ClaimCommission(c); err != nil || !ok {
		return err
	}
	fail := func(detail string) error { return apps.FinishCommission(c.Started, "", detail) }
	raw, err := ask(&model.Prompt{System: instructions, Question: pick.title + ". " + pick.brief, Caller: "studio-pilot", MaxTokens: 4096})
	if err != nil {
		return fail("Generation failed. Check the configured model.")
	}
	source := strings.TrimSpace(raw)
	if !Enabled() {
		return fail("Pilot disabled before review.")
	}
	if err := apps.ReviewCommission(c, source, ask); err != nil {
		return fail(err.Error())
	}
	issues, err := check(context.Background(), source, pick.tests)
	if err != nil {
		return fail("Browser checks could not finish.")
	}
	if len(issues) > 0 {
		return fail(strings.Join(issues, ". "))
	}
	if !Enabled() {
		return fail("Pilot disabled before delivery.")
	}
	return apps.FinishCommission(c.Started, source, fmt.Sprintf("Safety and startup checks passed. %d calculations passed at both 360px and 1280px.", len(pick.tests)))
}
