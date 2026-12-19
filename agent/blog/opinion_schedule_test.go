package blog

import (
	"fmt"
	"mu/internal/auth"
	"mu/internal/persist"
	"mu/internal/quota"
	"mu/internal/service"
	"mu/internal/tool"
	blogsvc "mu/service/blog"
	"mu/x402/gateway"
	"testing"
	"time"
)

func TestDefaultOpinionScheduleCoversTopics(t *testing.T) {
	t.Setenv("OPINIONS_PER_DAY", "8")
	want := len(opinionCategories())
	if want > maxDailyOpinions {
		want = maxDailyOpinions
	}
	if defaultDailyOpinions != 8 || dailyOpinions() != want {
		t.Fatalf("expected one per topic, got %d", dailyOpinions())
	}
	if opinionInterval(8) != 2*time.Hour {
		t.Fatal("eight topics should be spaced two hours apart")
	}
	categories := []string{"Tech", "UK"}
	if got := nextCategory(categories, map[string]bool{"tech": true}); got != "UK" {
		t.Fatalf("already published topic chosen: %s", got)
	}
	if got := nextCategory(categories, map[string]bool{"tech": true, "uk": true}); got != "" {
		t.Fatalf("topics repeated: %s", got)
	}
}

func TestEditorialChecksAreDurableAndBounded(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	now := time.Date(2026, 12, 19, 18, 30, 0, 0, time.UTC)
	calls := 0
	choose := func(time.Time) (string, string) { return "Tech", "" }
	publish := func(category string) error {
		calls++
		if category != "Tech" {
			t.Fatal(category)
		}
		// Prove the reservation is written before any paid work.
		c, err := loadCheckpoint()
		if err != nil || c.Outcome != "Attempt reserved" || c.LastAttempt.IsZero() {
			t.Fatalf("missing claim: %+v %v", c, err)
		}
		return fmt.Errorf("provider failed")
	}
	if err := runCheck(now, choose, publish); err == nil {
		t.Fatal("lost failure")
	}
	if err := runCheck(now.Add(time.Minute), choose, publish); err != nil || calls != 1 {
		t.Fatalf("same-hour replay: %d %v", calls, err)
	}
	c, err := loadCheckpoint()
	if err != nil || c.Outcome != "Publication failed" || !c.LastPublished.IsZero() {
		t.Fatalf("incorrect failure: %+v %v", c, err)
	}
	skip := func(time.Time) (string, string) { return "", "Daily limit reached" }
	if err := runCheck(now.Add(time.Hour), skip, publish); err != nil || calls != 1 {
		t.Fatalf("skip spent money: %d %v", calls, err)
	}
	if err := runCheck(now.Add(2*time.Hour), choose, func(string) error { calls++; return nil }); err != nil || calls != 2 {
		t.Fatalf("next run: %d %v", calls, err)
	}
	c, err = loadCheckpoint()
	if err != nil || c.Outcome != "Published" || c.LastPublished.IsZero() {
		t.Fatalf("missing outcome: %+v %v", c, err)
	}
}

func TestEditorialDoesNotRunWithUnreadableCheckpoint(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := persist.Write(checkpointKey, []byte("invalid json")); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := runCheck(time.Now(), func(time.Time) (string, string) { t.Fatal("unreadable checkpoint"); return "", "" }, func(string) error { t.Fatal("paid call"); return nil }); err == nil {
			t.Fatal("expected error")
		}
	}
}

func TestOpinionPublishesThroughNativeBlogTool(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := quota.LoadFromTree(); err != nil {
		t.Fatal(err)
	}
	oldGate, oldEnabled := service.Gate, quota.Enabled
	defer func() { service.Gate, quota.Enabled = oldGate, oldEnabled }()
	quota.Enabled = func() bool { return true }
	gateway.Configure()
	auth.SetAccountForTest(&auth.Account{ID: auth.MicroID, Name: auth.MicroName, Agent: true, Approved: true})
	defer auth.RemoveAccountForTest(auth.MicroID)
	blogsvc.Load()
	tool.DeriveTools()
	title := "A practical approach to reducing energy use"
	body := "A household considering its energy use can begin by observing when appliances are actually in use. Regular review helps identify changes that are appropriate to the household rather than assuming the same advice works in every situation. This [illustrative source](https://example.org/energy) provides a reference for the local test."
	now := time.Now()
	if err := runCheck(now, func(time.Time) (string, string) { return "Energy", "" }, func(category string) error { return publishOpinion(title, body, category) }); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, post := range blogsvc.PostsByAuthorID(auth.MicroID, "Micro") {
		if post.Title == title && post.AuthorID == auth.MicroID && !post.Private {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("native post not saved")
	}
	c, err := loadCheckpoint()
	if err != nil || c.Outcome != "Published" {
		t.Fatalf("missing publication: %+v %v", c, err)
	}
}
