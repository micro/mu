package apps

import (
	"context"
	"mu/internal/auth"
	"mu/internal/model"
	"mu/internal/persist"
	"mu/internal/service"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestBuildPublishesReferenceWithoutReadingConversationStore(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "build_event_test"
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true})
	defer auth.RemoveAccountForTest(owner)
	ctx := service.WithSourceThread(service.WithAccount(context.Background(), owner), "opaque-origin")
	var rsp BuildResponse
	if err := (Server{}).Build(ctx, &BuildRequest{Prompt: "A packing checklist", RequestKey: "event-test"}, &rsp); err != nil {
		t.Fatal(err)
	}
	j, err := readBuild(rsp.ID, owner)
	if err != nil || j.Thread != "opaque-origin" || !j.EventStored {
		t.Fatal("source/event not persisted")
	}
	j.State = "complete"
	j.App = &App{Slug: "event-test-app", Name: "Checklist", AuthorID: owner}
	if !checkpointBuild(j) {
		t.Fatal("checkpoint failed")
	}
	names, err := persist.List("outbox/log")
	if err != nil || len(names) < 2 {
		t.Fatal("missing events", err)
	}
	for _, name := range names {
		b, _ := persist.Read("outbox/log/" + name)
		if strings.Contains(string(b), "packing checklist") {
			t.Fatal("prompt copied into event")
		}
	}
	if _, err := readBuild(rsp.ID, "other"); err == nil {
		t.Fatal("foreign build accessible")
	}
}

func TestReadUsesEditedAppAndPreservesOmittedPrice(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "app-iteration-test"
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true})
	defer auth.RemoveAccountForTest(owner)
	ctx := service.WithAccount(context.Background(), owner)
	a, err := CreateApp(owner, "Iteration", "build-iteration-test", "", "", "<p>Original</p>", "", 7, false, "source-test")
	if err != nil {
		t.Fatal(err)
	}
	buildMu.Lock()
	buildJobs["iteration-test"] = &BuildJob{ID: "iteration-test", Account: owner, State: "complete", App: &App{Slug: a.Slug, AuthorID: owner, HTML: "<p>Original</p>"}}
	buildMu.Unlock()
	var edited EditResponse
	if err := (Server{}).Edit(ctx, &EditRequest{Slug: a.Slug, HTML: "<p>Updated</p>"}, &edited); err != nil {
		t.Fatal(err)
	}
	var read AppReadResponse
	if err := (Server{}).Read(ctx, &AppReadRequest{Slug: a.Slug}, &read); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(read.HTML, "Updated") || read.Source != "source-test" {
		t.Fatalf("stale app read: %+v", read)
	}
	if GetApp(a.Slug).Price != 7 {
		t.Fatal("omitted price reset app pricing")
	}
	var collection CollectionResponse
	if err := (Server{}).Collection(service.WithAccount(context.Background(), "another-owner"), &CollectionRequest{}, &collection); err != nil {
		t.Fatal(err)
	}
	if len(collection.Items) != 0 {
		t.Fatal("foreign app in collection")
	}
}

func TestEmptyBuildRetryBudget(t *testing.T) {
	j := &BuildJob{Question: "Explore central London in 3D", Attempts: 1}
	buildFailure(j, model.ErrEmptyText)
	p := buildPrompt(j)
	if j.State != "queued" || !strings.Contains(p.Question, j.Question) || p.MaxTokens <= buildTokens {
		t.Fatal("empty build should retry with the request intact and extra room")
	}
	j.Attempts = buildAttempts
	buildFailure(j, model.ErrEmptyText)
	if j.State != "failed" || !strings.Contains(j.Error, "no app") {
		t.Fatal("empty builds must stop at the existing attempt cap")
	}
	j.Attempts = 1
	buildFailure(j, context.Canceled)
	if j.State != "failed" {
		t.Fatal("cancellation must not trigger an automatic retry")
	}
}

func TestStudioBuildCompletionEvent(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "studio-build-event-owner"
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true})
	defer auth.RemoveAccountForTest(owner)
	for _, state := range []string{"complete", "failed"} {
		j, err := submitBuild("private build prompt", owner, "studio-test-"+state)
		if err != nil {
			t.Fatal(err)
		}
		j.State = state
		if !checkpointBuild(j) || !checkpointBuild(j) {
			t.Fatal("saving build")
		}
		keys, err := persist.List("outbox/log")
		if err != nil {
			t.Fatal(err)
		}
		count := 0
		for _, key := range keys {
			b, _ := persist.Read("outbox/log/" + key)
			if strings.Contains(string(b), j.ID) && strings.Contains(string(b), "apps.build.finished") {
				count++
				if strings.Contains(string(b), j.Prompt) {
					t.Fatal("prompt leaked into event")
				}
			}
		}
		if count != 1 {
			t.Fatalf("%s emitted %d completion events", state, count)
		}
	}
}

func TestBuildStatusExplainsIncompleteResponse(t *testing.T) {
	const raw = "atlascloud: failed to parse response: unexpected end of JSON input"
	j := &BuildJob{State: "failed", Error: raw}
	if got := buildStatus(j).Error; !strings.Contains(got, "try again") || strings.Contains(got, "JSON") || j.Error != raw {
		t.Fatal("explain incomplete responses without changing the stored diagnostic")
	}
}

func TestTruncatedStudioBuild(t *testing.T) {
	j := BuildJob{Prompt: "3D lighthouse", Attempts: 1, Candidate: &written{HTML: "<script>partial"}}
	repairBuild(&j, []string{incompleteDocument})
	if buildPrompt(&j).MaxTokens != 64000 || j.State != "queued" || j.Candidate != nil || strings.Contains(j.Question, "partial") || !strings.Contains(j.Question, j.Prompt) {
		t.Fatalf("bad repair: %+v", j)
	}
	j.Attempts = buildAttempts
	j.Candidate = &written{HTML: "<script>partial"}
	repairBuild(&j, []string{incompleteDocument})
	if j.State != "failed" || !strings.Contains(j.Error, "simpler scene") {
		t.Fatalf("bad terminal status: %+v", j)
	}
}

func TestStudioSceneAndSource(t *testing.T) {
	game := buildPrompt(&BuildJob{Prompt: "A 3D racing game"})
	utility := buildPrompt(&BuildJob{Prompt: "A tip calculator"})
	if game.MaxTokens <= utility.MaxTokens || !strings.Contains(game.System, "simultaneous input") || strings.Contains(utility.System, "compact widget") {
		t.Fatal("incorrect build profile")
	}
	a := deviceFixture(t)
	a.HTML = strings.Repeat("🌍", 2050)
	snapshotVersion(a, "first")
	var page SourceResponse
	req := SourceRequest{Slug: a.Slug}
	if (Server{}).Source(context.Background(), &req, &page) == nil {
		t.Fatal("unowned source returned")
	}
	ctx := service.WithAccount(context.Background(), a.AuthorID)
	if err := (Server{}).Source(ctx, &req, &page); err != nil || page.Next != 2048 {
		t.Fatal(err, page.Next)
	}
	req.Offset, req.Version = page.Next, page.Version
	if err := (Server{}).Source(ctx, &req, &page); err != nil || page.Next != 0 || page.HTML != "🌍🌍" {
		t.Fatal("page boundary", err)
	}
	snapshotVersion(a, "changed")
	if (Server{}).Source(ctx, &req, &page) == nil {
		t.Fatal("mixed revisions")
	}
}

func TestOwnerSourcePages(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "source-page-test"
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true})
	defer auth.RemoveAccountForTest(owner)
	src := "<p>" + strings.Repeat("🍏<&", 5000) + "</p>"
	a, err := CreateApp(owner, "Page test", "page-test-app", "", "", src, "", 0, false, "")
	if err != nil {
		t.Fatal(err)
	}
	ctx := service.WithAccount(context.Background(), owner)
	req := &AppReadRequest{Slug: a.Slug, Cursor: "start"}
	var got strings.Builder
	for req.Cursor != "" {
		var page AppReadResponse
		if err := (Server{}).Read(ctx, req, &page); err != nil {
			t.Fatal(err)
		}
		if !utf8.ValidString(page.HTML) || len(page.HTML) > 3600 {
			t.Fatal("bad page")
		}
		got.WriteString(page.HTML)
		req.Cursor = page.NextCursor
	}
	if got.String() != src {
		t.Fatal("incomplete source")
	}
	req.Cursor = "start"
	if err := (Server{}).Read(service.WithAccount(context.Background(), "other"), req, &AppReadResponse{}); err == nil {
		t.Fatal("foreign source")
	}
}
