package social

import (
	"fmt"
	"mu/internal/auth"
	"mu/internal/data"
	"mu/internal/model"
	"mu/internal/quota"
	"mu/internal/service"
	"mu/internal/tool"
	"mu/service/events"
	socialsvc "mu/service/social"
	"mu/x402/gateway"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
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

func TestInvalidEditorialResponsesGetOneRetryButExplicitSkipDoesNot(t *testing.T) {
	for _, tc := range []struct {
		name, answer, review, outcome string
		wantCalls                     int
	}{
		{"malformed proposal", "{}", "", "Invalid editorial proposal", 2},
		{"malformed review", `{"source":1,"text":"A helpful observation."}`, "I think so", "Invalid editorial review", 4},
		{"explicit skip", `{"source":0,"text":""}`, "", "Editor chose not to publish", 1},
		{"rejected", `{"source":1,"text":"A helpful observation."}`, "REJECT", "Proposal did not pass review", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			now := time.Date(2030, 1, 1, 10, 0, 0, 0, time.UTC)
			source := updateSource{"blog", "Useful article", "https://example.test/article"}
			calls := 0
			r := editorialRunner{
				sources: func(_, _ time.Time) []updateSource { return []updateSource{source} },
				recent:  func() []string { return nil },
				ask: func(p *model.Prompt) (string, error) {
					calls++
					if p.Caller == "social-update-review" {
						return tc.review, nil
					}
					return tc.answer, nil
				},
				publish:    func(string) error { t.Fatal("unapproved update published"); return nil },
				canPublish: func() bool { return true },
			}
			for _, at := range []time.Time{now, now.Add(time.Hour), now.Add(2 * time.Hour)} {
				if err := runUpdate(at, r); err != nil {
					t.Fatal(err)
				}
			}
			state, err := loadUpdateState()
			if err != nil || calls != tc.wantCalls || state.AttemptOutcome != tc.outcome {
				t.Fatalf("calls=%d state=%+v err=%v", calls, state, err)
			}
		})
	}
}

func TestUpdateTextBudgetIncludesSourceLink(t *testing.T) {
	source := updateSource{"news", "Useful source", "https://example.test/" + strings.Repeat("a", 250)}
	budget := updateTextBudget(source.URL)
	if budget >= 350 {
		t.Fatal("long link did not reduce budget")
	}
	p, _, ok := composeUpdate(fmt.Sprintf(`{"source":1,"text":%q}`, strings.Repeat("b", budget)), []updateSource{source}, nil)
	if !ok || utf8.RuneCountInString(p) != 500 {
		t.Fatalf("post length %d accepted=%t", len(p), ok)
	}
	if _, _, ok := composeUpdate(fmt.Sprintf(`{"source":1,"text":%q}`, strings.Repeat("b", budget+1)), []updateSource{source}, nil); ok {
		t.Fatal("oversize post accepted")
	}
}

// Exercise the real service tool, internal account authentication, gateway,
// native store, preview and durable state. Only the model responses are faked.
func TestEditorialPublishesThroughNativeSocialTool(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := quota.LoadFromTree(); err != nil {
		t.Fatal(err)
	}
	oldGate, oldEnabled := service.Gate, quota.Enabled
	defer func() { service.Gate, quota.Enabled = oldGate, oldEnabled }()
	quota.Enabled = func() bool { return true }
	gateway.Configure()
	// Match the live legacy Micro account: Agent is set, Approved is not.
	oldVerification := auth.VerificationRequired
	defer func() { auth.VerificationRequired = oldVerification }()
	auth.VerificationRequired = func() bool { return true }
	auth.SetAccountForTest(&auth.Account{ID: auth.MicroID, Name: auth.MicroName, Agent: true, Created: time.Now().Add(-365 * 24 * time.Hour)})
	defer auth.RemoveAccountForTest(auth.MicroID)
	const operator = "editorial-test-operator"
	auth.SetAccountForTest(&auth.Account{ID: operator, Admin: true})
	defer auth.RemoveAccountForTest(operator)
	if err := service.Register(socialsvc.Spec); err != nil {
		t.Fatal(err)
	}
	tool.DeriveTools()
	if reason := editorialPostingBlock(); !strings.Contains(reason, "cannot post") {
		t.Fatalf("legacy preflight failed to identify blocked account: %q", reason)
	}
	if err := publishSocialPost("A local test that must be rejected."); err == nil || !strings.Contains(err.Error(), "approve your account") {
		t.Fatalf("expected production posting error for legacy account: %v", err)
	}
	if err := auth.EnsureMicro(); err != nil {
		t.Fatal(err)
	}
	if reason := editorialPostingBlock(); reason != "" {
		t.Fatalf("legacy Micro still blocked after repair: %s", reason)
	}
	now := time.Now().UTC()
	r := editorialRunner{
		sources: func(_, _ time.Time) []updateSource {
			return []updateSource{{"blog", "A helpful article about saving energy", "https://micro.mu/blog/post?id=energy"}}
		},
		recent: recentMicroUpdates,
		ask: func(p *model.Prompt) (string, error) {
			if p.Caller == "social-update-review" {
				return "OK", nil
			}
			return `{"source":1,"text":"Small energy-saving changes can add up. This article offers a practical starting point."}`, nil
		},
		publish:    publishSocialPost,
		canPublish: func() bool { return true },
	}
	if err := runUpdate(now, r); err != nil {
		t.Fatal(err)
	}
	state, err := loadUpdateState()
	if err != nil || state.Outcome != "Published" || state.LastPublished.IsZero() {
		t.Fatalf("publication state: %+v %v", state, err)
	}
	posts := socialsvc.Threads()
	if len(posts) == 0 || posts[0].AuthorID != auth.MicroID || !strings.Contains(posts[0].Content, "practical starting point") {
		t.Fatalf("missing native Micro post: %+v", posts)
	}
	if !strings.Contains(socialsvc.UpdatesPreview(), "practical starting point") {
		t.Fatal("missing from feed preview")
	}
	var stored []*socialsvc.Message
	if err := data.LoadJSON("social.json", &stored); err != nil || len(stored) == 0 || stored[0].ID != posts[0].ID {
		t.Fatalf("missing durable social record: %+v %v", stored, err)
	}
}

func TestEditorialRecoveryReenrolsMissingScheduleButHonoursPause(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("SOCIAL_UPDATES", "on")
	auth.SetAccountForTest(&auth.Account{ID: auth.MicroID, Agent: true, Approved: true})
	defer auth.RemoveAccountForTest(auth.MicroID)
	defer events.DeleteAll(auth.MicroID)
	now := time.Now()
	if !activeEditorialSchedule(now) {
		t.Fatal("missing schedule was not recovered")
	}
	list := events.List(auth.MicroID)
	if len(list) != 1 || list[0].ID != ScheduleID {
		t.Fatal("missing recovered schedule")
	}
	want := list[0].When
	if !activeEditorialSchedule(now.Add(time.Hour)) || !events.List(auth.MicroID)[0].When.Equal(want) {
		t.Fatal("recovery moved the clock")
	}
	if err := events.EditOwned(auth.MicroID, func(records map[string]*events.Event) error {
		records[ScheduleID].Paused = true
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if activeEditorialSchedule(now.Add(time.Hour)) {
		t.Fatal("recovery ignored pause")
	}
	t.Setenv("SOCIAL_UPDATES", "off")
	if activeEditorialSchedule(now.Add(time.Hour)) {
		t.Fatal("recovery ignored opt-out")
	}
}
