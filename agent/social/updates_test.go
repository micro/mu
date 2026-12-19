package social

import (
	"fmt"
	"mu/internal/auth"
	"mu/internal/data"
	"mu/internal/model"
	"mu/service/events"
	"strings"
	"testing"
	"time"
)

func TestComposeUpdate(t *testing.T) {
	sources := []updateSource{{"blog", "A useful article", "https://micro.mu/blog/post?id=1"}, {"news", "Other story", "https://example.com/news"}}
	post, _, ok := composeUpdate(`{"source":1,"text":"A thoughtful public observation."}`, sources, nil)
	if !ok || post != "A thoughtful public observation.\nhttps://micro.mu/blog/post?id=1" {
		t.Fatalf("%q %t", post, ok)
	}
	for _, answer := range []string{`{"source":0,"text":""}`, `{"source":3,"text":"Unknown"}`, `{"source":1,"text":"See https://evil.test"}`, `not JSON`, `{"source":1,"text":"` + strings.Repeat("a", 351) + `"}`, `{"source":1,"text":"First\nSecond"}`} {
		if _, _, ok := composeUpdate(answer, sources, nil); ok {
			t.Errorf("accepted %s", answer)
		}
	}
	if _, _, ok := composeUpdate("```json\n{\"source\":1,\"text\":\"A thoughtful update.\"}\n```", sources, nil); !ok {
		t.Fatal("valid fenced JSON rejected")
	}
	if _, _, ok := composeUpdate(`{"source":1,"text":"A new take"}`, sources, []string{post}); ok {
		t.Fatal("repeated source")
	}
}

func TestUpdateWindowSurvivesRestartsAndSkipsUnchangedInputs(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	now := time.Date(2030, 2, 3, 10, 0, 0, 0, time.UTC)
	var sources []updateSource
	calls, posts := 0, 0
	var recent []string
	var cutoff time.Time
	prompt := func(p *model.Prompt) (string, error) {
		calls++
		if p.Caller == "social-update-review" {
			return "OK", nil
		}
		return `{"source":1,"text":"A useful observation."}`, nil
	}
	r := editorialRunner{
		sources: func(since, _ time.Time) []updateSource { cutoff = since; return sources },
		recent:  func() []string { return recent }, ask: prompt, canPublish: func() bool { return true },
		publish: func(post string) error { posts++; recent = append(recent, post); return nil },
	}
	run := func(at time.Time) {
		t.Helper()
		if err := runUpdate(at, r); err != nil {
			t.Fatal(err)
		}
	}
	run(now)
	state, _ := loadUpdateState()
	if calls != 0 || state.LastCheck != now || !state.LastAttempt.IsZero() {
		t.Fatalf("empty check: %+v calls=%d", state, calls)
	}
	sources = []updateSource{{"news", "Useful news", "https://example.com/one"}}
	run(now.Add(30 * time.Minute))
	if calls != 0 {
		t.Fatal("repeat check in same hour")
	}
	run(now.Add(time.Hour))
	if calls != 2 || posts != 1 {
		t.Fatalf("model calls=%d posts=%d", calls, posts)
	}
	if !cutoff.Equal(now.Add(-time.Hour)) {
		t.Fatal("missing overlap", cutoff)
	}
	// Every call reloads persisted state, including across worker restarts.
	run(now.Add(80 * time.Minute))
	run(now.Add(2 * time.Hour))
	if calls != 2 || posts != 1 {
		t.Fatal("unchanged cached material consumed credits")
	}
	state, _ = loadUpdateState()
	if !state.LastCheck.Equal(now.Add(2*time.Hour)) || !state.LastAttempt.Equal(now.Add(time.Hour)) || state.LastPublished.IsZero() || !strings.Contains(state.Outcome, "No new") {
		t.Fatalf("checkpoint did not distinguish check, attempt and publish: %+v", state)
	}
	// Changed material on an already-published link is also not worth reposting.
	sources[0].Text = "An updated description"
	run(now.Add(3 * time.Hour))
	if calls != 2 {
		t.Fatal("reconsidered already published source")
	}
	sources = []updateSource{{"news", "Another useful source", "https://example.com/two"}}
	r.ask = func(p *model.Prompt) (string, error) {
		calls++
		if p.Caller == "social-update-review" {
			return "OK", nil
		}
		return `{"source":1,"text":"A distinct observation."}`, nil
	}
	run(now.Add(12 * time.Hour))
	run(now.Add(12*time.Hour + time.Minute))
	if calls != 4 || posts != 2 || !cutoff.Equal(now.Add(12*time.Hour-maxUpdateLookback)) {
		t.Fatalf("outage catch-up calls=%d posts=%d cutoff=%v", calls, posts, cutoff)
	}
}

func TestRejectedAndUnshortlistedSourcesAreNotReconsidered(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	now := time.Date(2030, 1, 1, 10, 0, 0, 0, time.UTC)
	var sources []updateSource
	for i := 0; i < maxUpdateSources+2; i++ {
		sources = append(sources, updateSource{"news", fmt.Sprint(i), fmt.Sprintf("https://example.test/%d", i)})
	}
	calls := 0
	r := editorialRunner{sources: func(time.Time, time.Time) []updateSource { return sources }, recent: func() []string { return nil }, ask: func(*model.Prompt) (string, error) { calls++; return `{"source":0,"text":""}`, nil }}
	if err := runUpdate(now, r); err != nil {
		t.Fatal(err)
	}
	if err := runUpdate(now.Add(time.Hour), r); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatal("unchanged snapshot reconsidered", calls)
	}
	sources[0].Text = "Material changed"
	if err := runUpdate(now.Add(2*time.Hour), r); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatal("changed material not considered", calls)
	}
}

func TestLegacyAttemptAndInterruptedClaimFailClosed(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	now := time.Date(2030, 1, 1, 10, 0, 0, 0, time.UTC)
	if err := data.SaveJSON(updateStateFile, updateState{LastAttempt: now}); err != nil {
		t.Fatal(err)
	}
	r := editorialRunner{recent: func() []string { return nil }, sources: func(time.Time, time.Time) []updateSource { t.Fatal("replayed legacy reservation"); return nil }}
	if err := runUpdate(now.Add(5*time.Minute), r); err != nil {
		t.Fatal(err)
	}
	source := updateSource{"news", "News", "https://example.test/news"}
	state := updateState{LastCheck: now, LastAttempt: now, Outcome: "Attempt reserved", Seen: map[string]time.Time{sourceFingerprint(source): now}}
	if err := data.SaveJSON(updateStateFile, state); err != nil {
		t.Fatal(err)
	}
	r.sources = func(time.Time, time.Time) []updateSource { return []updateSource{source} }
	r.ask = func(*model.Prompt) (string, error) {
		t.Fatal("replayed interrupted attempt with unchanged material")
		return "", nil
	}
	if err := runUpdate(now.Add(time.Hour), r); err != nil {
		t.Fatal(err)
	}
	if err := data.SaveFile(updateStateFile, "not JSON"); err != nil {
		t.Fatal(err)
	}
	if err := runUpdate(now.Add(2*time.Hour), r); err == nil {
		t.Fatal("corrupt checkpoint accepted")
	}
}

func TestEditorialScheduleDoesNotMoveOnRestart(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("SOCIAL_UPDATES", "true")
	defer events.DeleteAll(auth.MicroID)
	now := time.Date(2030, 1, 1, 10, 47, 0, 0, time.UTC)
	if err := EnsureSchedule(now); err != nil {
		t.Fatal(err)
	}
	if err := EnsureSchedule(now.Add(2 * time.Hour)); err != nil {
		t.Fatal(err)
	}
	list := events.List(auth.MicroID)
	if len(list) != 1 || list[0].ID != ScheduleID || list[0].Kind != ScheduleKind || list[0].Repeat != events.RepeatHourly || !list[0].When.Equal(now.Truncate(time.Hour).Add(time.Hour)) {
		t.Fatalf("schedule moved or duplicated: %+v", list)
	}
	var stored []*events.Event
	if err := data.LoadJSON("events.json", &stored); err != nil || len(stored) != 1 || stored[0].ID != ScheduleID || !stored[0].When.Equal(list[0].When) {
		t.Fatalf("schedule did not persist: %+v %v", stored, err)
	}
}

func TestEditorialRetriesDefiniteModelFailureOnlyOnce(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	now := time.Date(2030, 1, 1, 10, 0, 0, 0, time.UTC)
	src := updateSource{"blog", "A useful source", "https://example.test/article"}
	sourceAt := now.Add(-3 * time.Hour)
	calls := 0
	r := editorialRunner{
		sources: func(since, _ time.Time) []updateSource {
			if sourceAt.Before(since) {
				return nil
			}
			return []updateSource{src}
		},
		recent: func() []string { return nil },
		ask: func(p *model.Prompt) (string, error) {
			calls++
			if p.MaxTokens < 1024 {
				t.Fatal("reasoning model cannot return a completion in tiny budget")
			}
			return "", fmt.Errorf("temporary provider error")
		},
	}
	for _, at := range []time.Time{now, now.Add(time.Minute), now.Add(time.Hour), now.Add(2 * time.Hour), now.Add(3 * time.Hour)} {
		if err := runUpdate(at, r); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 2 {
		t.Fatalf("expected one bounded retry, got %d calls", calls)
	}
	state, err := loadUpdateState()
	if err != nil {
		t.Fatal(err)
	}
	if !state.RetrySince.IsZero() {
		t.Fatalf("retry window was not consumed: %+v", state)
	}
}

func TestEditorialRetryWindowRemainsBoundedAfterDowntime(t *testing.T) {
	now := time.Date(2030, 1, 2, 10, 0, 0, 0, time.UTC)
	state := updateState{LastCheck: now.Add(-12 * time.Hour), RetrySince: now.Add(-24 * time.Hour)}
	if got, want := updateCutoff(state, now), now.Add(-maxUpdateLookback); !got.Equal(want) {
		t.Fatalf("retry cutoff = %v, want %v", got, want)
	}
}

func TestEditorialRecoverySharesHourlyClaim(t *testing.T) {
	now := time.Date(2030, 1, 1, 10, 5, 0, 0, time.UTC)
	if !editorialDue(updateState{}, now) {
		t.Fatal("first run delayed")
	}
	for _, state := range []updateState{{LastCheck: now}, {LastAttempt: now}} {
		if editorialDue(state, now.Add(time.Minute)) {
			t.Fatal("duplicate recovery after claim")
		}
		if !editorialDue(state, now.Add(time.Hour)) {
			t.Fatal("missed next hour")
		}
	}
}
