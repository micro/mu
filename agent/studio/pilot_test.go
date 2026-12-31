package studio

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"mu/internal/model"
	"mu/internal/thread"
	"mu/service/apps"
	"mu/service/browser"
)

func TestChoose(t *testing.T) {
	needs := []string{"a budget planner", "monthly budget", "exchange rate"}
	for _, tc := range []struct {
		installed []string
		want      string
		n         int
	}{
		{nil, "Household Budget", 2},
		{[]string{"monthly-budget"}, "Currency Converter", 1},
		{[]string{"monthly-budget", "currency converter"}, "Leave Now", 0},
		{[]string{"household budget", "currency converter", "leave now"}, "", -1},
	} {
		pick, n := choose(needs, tc.installed)
		if pick.title != tc.want || n != tc.n {
			t.Fatal(pick, n)
		}
	}
}

const draft = `<!doctype html><html><head><title>Leave Now</title></head><body><h1>Leave Now</h1><script>document.title="Leave Now"</script></body></html>`

func TestPilotOnce(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("STUDIO_AGENT", "")
	var calls atomic.Int32
	ask := func(p *model.Prompt) (string, error) {
		calls.Add(1)
		if p.Caller == "app-safety" {
			return "SAFE", nil
		}
		if p.Caller != "studio-pilot" || p.MaxTokens != 8192 || strings.Contains(p.Question, "private-sentinel") {
			t.Error("invalid prompt")
		}
		return draft, nil
	}
	check := func(ctx context.Context, source string, cases []browser.Calculation) ([]string, error) {
		if source != draft || len(cases) != 3 {
			t.Error("wrong draft or tests")
		}
		return nil, nil
	}
	pick, count := choose([]string{"when to leave private-sentinel"}, nil)
	c0 := approved(t, pick, count)
	run := func() {
		if err := build(c0, pick, ask, check); err != nil {
			t.Error(err)
		}
	}
	run()
	if calls.Load() != 0 {
		t.Fatal("disabled run")
	}
	t.Setenv("STUDIO_AGENT", "pilot")
	var workers sync.WaitGroup
	for range 2 {
		workers.Go(run)
	}
	workers.Wait()
	run()
	c, err := apps.StudioCommission()
	if err != nil || c == nil || c.State != "review" || c.HTML != draft || calls.Load() != 2 || c.Requests != 1 {
		t.Fatal(c, err, calls.Load())
	}
}

func TestInterruptedAndFailedPilot(t *testing.T) {
	t.Setenv("STUDIO_AGENT", "pilot")
	for _, mode := range []string{"interrupted", "blocked", "unavailable", "wrong answer"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			c0 := approved(t, backlog[0], 0)
			if mode == "interrupted" {
				if ok, err := apps.ClaimCommission(c0); err != nil || !ok {
					t.Fatal(err)
				}
			}
			calls := 0
			ask := func(p *model.Prompt) (string, error) {
				calls++
				if p.Caller == "app-safety" {
					if mode == "blocked" {
						return "BLOCK", nil
					}
					return "SAFE", nil
				}
				return draft, nil
			}
			check := func(context.Context, string, []browser.Calculation) ([]string, error) {
				if mode == "blocked" {
					t.Fatal("executed a blocked draft")
				}
				if mode == "unavailable" {
					return nil, errors.New("offline")
				}
				return []string{"Calculation failed"}, nil
			}
			for range 2 {
				if err := build(c0, backlog[0], ask, check); err != nil {
					t.Fatal(err)
				}
			}
			c, err := apps.StudioCommission()
			if err != nil || c == nil || c.HTML != "" {
				t.Fatal(c, err)
			}
			if mode == "interrupted" {
				if calls != 0 || c.State != "started" {
					t.Fatal(c, calls)
				}
			} else if calls != 2 || c.State != "failed" {
				t.Fatal(c, calls)
			}
		})
	}
}

func approved(t *testing.T, p opportunity, n int) apps.Commission {
	t.Helper()
	c := apps.Commission{Owner: "operator", Week: "2026-W01", Title: p.title, Issue: p.number, Brief: p.brief, Requests: n, Started: time.Now()}
	if err := apps.ProposeCommission(c); err != nil {
		t.Fatal(err)
	}
	if err := apps.UpdateProposal(c.Owner, c.Week, "approve"); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestWeeklyDecision(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	c := apps.Commission{Owner: "weekly-admin", Week: "2026-W02", Title: "Leave Now", Brief: "test", Started: time.Now()}
	if err := apps.ProposeCommission(c); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := notify(&c); err != nil {
			t.Fatal(err)
		}
	}
	th := thread.Open(c.Owner, "studio", "studio-proposal-"+c.Week)
	msgs := thread.Messages(c.Owner, th.ID, 10)
	if len(msgs) != 1 || !strings.Contains(msgs[0].Text, "Roadmap idea only") {
		t.Fatal(msgs)
	}
	if ok, err := apps.ClaimCommission(c); ok || err != nil {
		t.Fatal("unapproved claim", err)
	}
	if apps.UpdateProposal("other", c.Week, "approve") == nil || apps.UpdateProposal(c.Owner, "stale", "approve") == nil {
		t.Fatal("wrong approval")
	}
	if err := apps.UpdateProposal(c.Owner, c.Week, "close"); err != nil {
		t.Fatal(err)
	}
	if err := apps.ProposeCommission(c); err != nil {
		t.Fatal(err)
	}
	old, err := apps.StudioCommission()
	if err != nil || old.State != "closed" {
		t.Fatal(old, err)
	}
	c.Week = "2026-W03"
	c.Title = "New"
	if err := apps.ProposeCommission(c); err != nil {
		t.Fatal(err)
	}
	next, err := apps.StudioCommission()
	if err != nil || next.State != "pending" || len(next.Previous) != 1 {
		t.Fatal(next, err)
	}
}
