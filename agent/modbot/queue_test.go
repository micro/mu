package modbot

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"mu/agent/micro"
	"mu/internal/auth"
	"mu/internal/data"
	"mu/internal/event"
	"mu/internal/flag"
	"mu/internal/service"
	"mu/service/apps"
	"mu/service/blog"
	"mu/service/events"
	"mu/service/mail"
	"mu/service/social"
)

func consumeModerationEvents(t *testing.T, consumer string, count int) []event.Record {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var records []event.Record
	err := event.Consume(ctx, consumer, []string{event.ContentPublished, event.ContentHidden, event.ContentRestored}, func(record event.Record) error {
		if err := ingest(record); err != nil {
			return err
		}
		records = append(records, record)
		if len(records) == count {
			cancel()
		}
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("consume moderation events: %v", err)
	}
	if len(records) != count {
		t.Fatalf("consumed %d moderation events, want %d", len(records), count)
	}
	return records
}

func exercisePublicFixtureLifecycle(t *testing.T) {
	t.Helper()
	const owner = "moderation-fixture-owner"
	auth.SetAccountForTest(&auth.Account{ID: owner, Name: "Fixture owner", Approved: true})
	defer auth.RemoveAccountForTest(owner)

	post, err := blog.CreatePostRecord("Fixture post", "A real public fixture article with enough text to exercise the moderation lifecycle safely.", "Fixture owner", owner, "", false)
	if err != nil {
		t.Fatal(err)
	}
	comment, err := blog.CreateComment(post.ID, "A real public fixture comment.", "Fixture owner", owner)
	if err != nil {
		t.Fatal(err)
	}
	slug := fmt.Sprintf("moderation-fixture-%d", time.Now().UnixNano())
	appRecord, err := apps.CreateApp(owner, "Moderation fixture", slug, "A harmless public fixture app.", "Fixture", `<!doctype html><html><body><main>Moderation fixture</main></body></html>`, "", 0, true)
	if err != nil {
		t.Fatal(err)
	}
	socialResponse := new(social.PostResponse)
	if err := (social.Server{}).Post(service.WithAccount(context.Background(), owner), &social.PostRequest{Content: "A real public fixture update."}, socialResponse); err != nil {
		t.Fatal(err)
	}

	want := map[string]event.PublicationContent{}
	for kind, id := range map[string]string{"post": post.ID, "comment": comment.ID, "app": appRecord.Slug, "social": socialResponse.ID} {
		publication, ok := Publication(kind, id)
		if !ok || publication.Owner != owner || publication.Revision == "" {
			t.Fatalf("%s canonical public fixture: ok=%t publication=%+v", kind, ok, publication)
		}
		want[kind] = publication
	}

	for _, record := range consumeModerationEvents(t, "modbot-public-lifecycle-fixture", len(want)) {
		publication, ok := want[record.Service]
		if !ok || record.Type != event.ContentPublished || record.Account != publication.Owner || record.Resource != publication.ID || record.Version != publication.Revision || len(record.Data) != 0 {
			t.Fatalf("publication event does not identify canonical source without content: %+v want=%+v", record, publication)
		}
	}

	_, rows, err := Snapshot()
	if err != nil || len(rows) != len(want) {
		t.Fatalf("public fixtures did not reach durable queue: %v %+v", err, rows)
	}
	byKind := map[string]Review{}
	for _, row := range rows {
		publication, ok := want[row.Kind]
		if !ok || row.ID != publication.ID || row.Owner != publication.Owner || row.Revision != publication.Revision || row.Status != "pending" {
			t.Fatalf("queue row does not match canonical fixture: %+v", row)
		}
		byKind[row.Kind] = row
		if err := Resolve(row.Key, true); err != nil {
			t.Fatalf("hide %s: %v", row.Kind, err)
		}
	}
	for _, record := range consumeModerationEvents(t, "modbot-public-lifecycle-fixture", len(want)) {
		if record.Type != event.ContentHidden || record.Resource != want[record.Service].ID || record.Version != want[record.Service].Revision || record.Correlation == "" {
			t.Fatalf("hide event does not identify canonical transition: %+v", record)
		}
	}

	var notices []Review
	r := runner{
		canAsk: func() bool { return false },
		classify: func(string, string) (string, error) {
			t.Fatal("fixture lifecycle attempted model review")
			return "", nil
		},
		current: current,
		hide: func(event.PublicationContent, string) (bool, string, error) {
			t.Fatal("fixture lifecycle attempted an extra hide")
			return false, "", nil
		},
		notify: func(review Review) error {
			if err := sendNotice(review); err != nil {
				return err
			}
			notices = append(notices, review)
			return nil
		},
	}
	now := time.Date(2026, 12, 20, 6, 0, 0, 0, time.UTC)
	if err := drain(now, r); err != nil {
		t.Fatal(err)
	}
	for kind, row := range byKind {
		if !flag.IsHidden(kind, row.ID) {
			t.Fatalf("%s fixture was not reversibly hidden", kind)
		}
		if err := Appeal(row.Key, owner); err != nil {
			t.Fatalf("appeal %s: %v", kind, err)
		}
		if err := Resolve(row.Key, false); err != nil {
			t.Fatalf("restore %s: %v", kind, err)
		}
	}
	for _, record := range consumeModerationEvents(t, "modbot-public-lifecycle-fixture", len(want)) {
		if record.Type != event.ContentRestored || record.Resource != want[record.Service].ID || record.Version != want[record.Service].Revision || record.Correlation == "" {
			t.Fatalf("restore event does not identify canonical transition: %+v", record)
		}
	}
	if err := drain(now.Add(time.Hour), r); err != nil {
		t.Fatal(err)
	}

	_, rows, err = Snapshot()
	if err != nil || len(rows) != len(want) {
		t.Fatalf("restored fixture queue: %v %+v", err, rows)
	}
	for _, row := range rows {
		if flag.IsHidden(row.Kind, row.ID) || row.Status != "cleared" || !row.Appealed || row.Notice != noticeRestored || row.NoticeStatus != "sent" {
			t.Fatalf("%s lifecycle did not complete: %+v", row.Kind, row)
		}
	}
	if len(notices) != len(want)*2 {
		t.Fatalf("sent %d author notices, want one hide and restore notice per fixture", len(notices))
	}
	counts := map[string]map[string]int{}
	for _, notice := range notices {
		message := mail.FindMessageByMessageID(noticeMessageID(notice))
		if message == nil || message.ToID != owner || !strings.Contains(message.Body, notice.ID) {
			t.Fatalf("%s %s author notice was not delivered locally: %+v", notice.Kind, notice.Notice, message)
		}
		if counts[notice.Kind] == nil {
			counts[notice.Kind] = map[string]int{}
		}
		counts[notice.Kind][notice.Notice]++
	}
	for kind := range want {
		if counts[kind][noticeHidden] != 1 || counts[kind][noticeRestored] != 1 {
			t.Fatalf("%s notice sequence: %+v", kind, counts[kind])
		}
	}
	if err := data.DeleteFile(stateFile); err != nil {
		t.Fatalf("reset fixture queue: %v", err)
	}
}

func TestDurableQueueBudgetAndUnchangedInputs(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	inputs := map[string]event.PublicationContent{}
	for i := 0; i < maxCalls+2; i++ {
		id := fmt.Sprint(i)
		inputs[id] = event.PublicationContent{Kind: "post", ID: id, Owner: "owner", Revision: "r1", Text: "Public writing"}
	}
	if err := edit(func(s *store) bool {
		for _, c := range inputs {
			add(s, c, false, now)
			add(s, c, false, now)
		}
		return true
	}); err != nil {
		t.Fatal(err)
	}
	calls := 0
	r := runner{canAsk: func() bool { return true }, classify: func(_, _ string) (string, error) { calls++; return "OK", nil }, current: func(v Review) (event.PublicationContent, bool) { c, ok := inputs[v.ID]; return c, ok }, hide: func(event.PublicationContent, string) (bool, string, error) {
		t.Fatal("cleared content hidden")
		return false, "", nil
	}, notify: func(Review) error { t.Fatal("unexpected notice"); return nil }}
	for _, at := range []time.Time{now, now.Add(time.Minute)} {
		if err := drain(at, r); err != nil {
			t.Fatal(err)
		}
	}
	if calls != maxCalls {
		t.Fatalf("model calls %d", calls)
	}
	// The next hourly pass reads the persisted checkpoint and processes only the remainder.
	if err := drain(now.Add(time.Hour), r); err != nil {
		t.Fatal(err)
	}
	if calls != len(inputs) {
		t.Fatalf("didn't process backlog: %d", calls)
	}
	if err := drain(now.Add(2*time.Hour), r); err != nil {
		t.Fatal(err)
	}
	if calls != len(inputs) {
		t.Fatal("unchanged input charged again")
	}
	c := inputs["0"]
	if err := edit(func(s *store) bool { add(s, c, true, now); add(s, c, true, now); return true }); err != nil {
		t.Fatal(err)
	}
	if err := drain(now.Add(3*time.Hour), r); err != nil {
		t.Fatal(err)
	}
	if calls != len(inputs)+1 {
		t.Fatal("report did not receive exactly one reconsideration")
	}
}

func TestUnavailableInferenceDoesNotStarveLocalTransitions(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	now := time.Date(2026, 12, 19, 13, 0, 0, 0, time.UTC)
	inputs := map[string]event.PublicationContent{}
	if err := edit(func(s *store) bool {
		for i := 0; i < maxBatch+1; i++ {
			id := fmt.Sprintf("ordinary-%02d", i)
			inputs[id] = event.PublicationContent{Kind: "post", ID: id, Owner: "owner", Revision: "r1", Text: "Ordinary public writing"}
			k := fmt.Sprintf("a-%02d", i)
			s.Reviews[k] = Review{Key: k, Kind: "post", ID: id, Owner: "owner", Revision: "r1", Status: "pending", Created: now, Updated: now.Add(-time.Hour)}
		}
		inputs["deterministic"] = event.PublicationContent{Kind: "post", ID: "deterministic", Owner: "owner", Revision: "r1", Text: "This contains fuck for the deterministic boundary."}
		s.Reviews["z-deterministic"] = Review{Key: "z-deterministic", Kind: "post", ID: "deterministic", Owner: "owner", Revision: "r1", Status: "decision", Verdict: "HARMFUL", Created: now}
		inputs["notice"] = event.PublicationContent{Kind: "post", ID: "notice", Owner: "owner", Revision: "r1", Text: "Already hidden"}
		s.Reviews["z-notice"] = Review{Key: "z-notice", Kind: "post", ID: "notice", Owner: "owner", Revision: "r1", Status: "notice", Verdict: "HARMFUL", Created: now}
		return true
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := flag.AdminFlagRevisionTransition("post", "notice", "r1", "system:moderation"); err != nil {
		t.Fatal(err)
	}
	hidden := map[string]bool{}
	noticed := map[string]bool{}
	inspected := map[string]int{}
	inspections := 0
	r := runner{
		canAsk: func() bool { return false },
		classify: func(_, _ string) (string, error) {
			t.Fatal("model called without a provider")
			return "", nil
		},
		current: func(v Review) (event.PublicationContent, bool) {
			inspections++
			inspected[v.ID]++
			c, ok := inputs[v.ID]
			return c, ok
		},
		hide: func(c event.PublicationContent, _ string) (bool, string, error) {
			hidden[c.ID] = true
			transition, err := flag.ModbotFlagTransition(c.Kind, c.ID, c.Revision, "test")
			return err == nil, transition, err
		},
		notify: func(v Review) error {
			noticed[v.ID] = true
			return nil
		},
	}
	if err := drain(now, r); err != nil {
		t.Fatal(err)
	}
	if !hidden["deterministic"] || !noticed["deterministic"] || !noticed["notice"] {
		t.Fatalf("local transitions were starved: hidden=%v noticed=%v", hidden, noticed)
	}
	if inspections != maxBatch {
		t.Fatalf("inspected %d sources, want bounded batch %d", inspections, maxBatch)
	}
	if err := drain(now.Add(time.Hour), r); err != nil {
		t.Fatal(err)
	}
	if inspected["ordinary-32"] == 0 {
		t.Fatal("persisted inspection order did not advance to later pending content")
	}
}

func TestReviewNeverUsesPrivateOrStaleSource(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	blog.Load()
	exercisePublicFixtureLifecycle(t)
	p, err := blog.CreatePostRecord("Public", "A normal public article for a moderation review. More than fifty characters.", "Owner", "ref-owner", "", false)
	if err != nil {
		t.Fatal(err)
	}
	private, err := blog.CreatePostRecord("Private", "A private article must never be supplied to a moderation model. More than fifty characters.", "Owner", "ref-owner", "", true)
	if err != nil {
		t.Fatal(err)
	}
	c, _ := blog.ModerationPublication("post", p.ID)
	if err := ingest(event.Record{Type: event.ContentPublished, Service: "post", Account: c.Owner, Resource: c.ID, Version: c.Revision}); err != nil {
		t.Fatal(err)
	}
	if err := ingest(event.Record{Type: event.ContentReported, Service: "post", Account: "reporter", Resource: private.ID}); err != nil {
		t.Fatal(err)
	}
	_, list, err := Snapshot()
	if err != nil || len(list) != 1 {
		t.Fatalf("private content entered queue: %v %+v", err, list)
	}
	// The same real public record proves the reversible visibility lifecycle.
	now := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	if _, err := flag.AdminFlagRevisionTransition(c.Kind, c.ID, c.Revision, "system:moderation"); err != nil {
		t.Fatal(err)
	}
	if err := recordVisibility(event.Record{Type: event.ContentHidden, Service: c.Kind, Account: "operator", Resource: c.ID, Version: c.Revision}, c, now); err != nil {
		t.Fatal(err)
	}
	var notices []Review
	r := runner{
		canAsk: func() bool { return false },
		current: func(Review) (event.PublicationContent, bool) {
			return blog.ModerationPublication("post", c.ID)
		},
		notify: func(v Review) error {
			notices = append(notices, v)
			return nil
		},
	}
	if err := drain(now, r); err != nil {
		t.Fatal(err)
	}
	_, list, err = Snapshot()
	if err != nil || len(list) != 1 || list[0].Status != "hidden" || list[0].Notice != noticeHidden || list[0].NoticeStatus != "sent" {
		t.Fatalf("hidden notice not durable: %v %+v", err, list)
	}
	k := list[0].Key
	for _, id := range []string{c.Owner, "different-owner"} {
		auth.SetAccountForTest(&auth.Account{ID: id, Name: id})
		defer auth.RemoveAccountForTest(id)
	}
	request := func(owner, method string, csrf bool) *http.Request {
		session, err := auth.CreateSession(owner)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(method, "/agent/modbot/appeal?review="+k, nil)
		r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
		if csrf {
			r.Header.Set("X-CSRF-Token", auth.CSRFToken(r))
		}
		return r
	}
	w := httptest.NewRecorder()
	AppealHandler(w, request("different-owner", http.MethodGet, false))
	if w.Code != http.StatusNotFound {
		t.Fatalf("another account discovered appeal metadata: %d", w.Code)
	}
	w = httptest.NewRecorder()
	AppealHandler(w, request(c.Owner, http.MethodGet, false))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Request human review") {
		t.Fatalf("author appeal page: %d %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	AppealHandler(w, request(c.Owner, http.MethodPost, false))
	if w.Code != http.StatusForbidden {
		t.Fatalf("appeal accepted without CSRF: %d", w.Code)
	}
	w = httptest.NewRecorder()
	AppealHandler(w, request(c.Owner, http.MethodPost, true))
	if w.Code != http.StatusSeeOther {
		t.Fatalf("author appeal failed: %d %s", w.Code, w.Body.String())
	}
	if err := Appeal(k, c.Owner); err != nil {
		t.Fatalf("appeal was not idempotent: %v", err)
	}
	if err := Resolve(k, false); err != nil {
		t.Fatal(err)
	}
	if flag.IsHidden(c.Kind, c.ID) {
		t.Fatal("approved appeal remained hidden")
	}
	if err := drain(now.Add(time.Hour), r); err != nil {
		t.Fatal(err)
	}
	_, list, err = Snapshot()
	if err != nil || len(list) != 1 || list[0].Status != "cleared" || list[0].Notice != noticeRestored || list[0].NoticeStatus != "sent" || !list[0].Appealed {
		t.Fatalf("restoration notice not durable: %v %+v", err, list)
	}
	if len(notices) != 2 || notices[0].Notice != noticeHidden || notices[1].Notice != noticeRestored || notices[0].NoticeID == "" || notices[1].NoticeID == "" {
		t.Fatalf("notice sequence %v", notices)
	}
	firstRestoration := notices[1].NoticeID
	// A later cycle on the same immutable revision is a new transition, not a
	// retry of the earlier mail delivery.
	if _, err := flag.AdminFlagRevisionTransition(c.Kind, c.ID, c.Revision, "system:moderation"); err != nil {
		t.Fatal(err)
	}
	if err := recordVisibility(event.Record{Type: event.ContentHidden, Service: c.Kind, Account: "operator", Resource: c.ID, Version: c.Revision}, c, now.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := drain(now.Add(2*time.Hour), r); err != nil {
		t.Fatal(err)
	}
	if err := Appeal(k, c.Owner); err != nil {
		t.Fatal(err)
	}
	if err := Resolve(k, false); err != nil {
		t.Fatal(err)
	}
	if err := drain(now.Add(3*time.Hour), r); err != nil {
		t.Fatal(err)
	}
	if len(notices) != 4 || notices[3].Notice != noticeRestored || notices[3].NoticeID == "" || notices[3].NoticeID == firstRestoration {
		t.Fatalf("repeated restoration reused delivery identity: %v", notices)
	}
	stale := c
	stale.Revision = "stale"
	if hidden, _, err := hide(stale, "HARMFUL"); hidden || err != nil {
		t.Fatal("stale moderation action")
	}
	bad, err := blog.CreatePostRecord("Safety test", "This deliberately contains fuck for the deterministic moderation boundary.", "Owner", "ref-owner", "", false)
	if err != nil {
		t.Fatal(err)
	}
	bc, _ := blog.ModerationPublication("post", bad.ID)
	_ = ingest(event.Record{Type: event.ContentPublished, Service: "post", Account: bc.Owner, Resource: bc.ID, Version: "stale"})
	if flag.IsHidden("post", bad.ID) {
		t.Fatal("stale hide")
	}
	if err := ingest(event.Record{Type: event.ContentPublished, Service: "post", Account: bc.Owner, Resource: bc.ID, Version: bc.Revision}); err != nil {
		t.Fatal(err)
	}
	if !flag.IsHidden("post", bad.ID) {
		t.Fatal("current deterministic violation was not hidden")
	}
	_, queued, err := Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	var immediate Review
	for _, row := range queued {
		if row.ID == bad.ID {
			immediate = row
			break
		}
	}
	if immediate.Status != "notice" || immediate.Notice != noticeHidden || immediate.NoticeStatus != "pending" || immediate.NoticeID == "" {
		t.Fatalf("immediate hide lacked transition metadata: %+v", immediate)
	}
	if err := recordVisibility(event.Record{Type: event.ContentHidden, Service: bc.Kind, Account: "system:modbot:HARMFUL", Resource: bc.ID, Version: bc.Revision, Correlation: immediate.Transition}, bc, now.Add(4*time.Hour)); err != nil {
		t.Fatal(err)
	}
	_, queued, err = Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range queued {
		if row.ID == bad.ID && row.NoticeID != immediate.NoticeID {
			t.Fatalf("visibility event duplicated immediate notice: before=%s after=%s", immediate.NoticeID, row.NoticeID)
		}
	}
	if err := flag.ApproveRevision("post", p.ID, c.Revision); err != nil {
		t.Fatal(err)
	}
	if hidden, _, err := hide(c, "HARMFUL"); hidden || err != nil {
		t.Fatal("operator approval overwritten")
	}
	if flag.IsApprovedRevision("post", p.ID, "new-revision") {
		t.Fatal("historical approval bypassed changed content")
	}
}
func TestSystemScheduleAndIdentity(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	register()
	a := micro.Get(ID)
	if a == nil || !a.NoTools || len(a.Tools) != 0 {
		t.Fatal("Modbot not registered with no tools")
	}
	now := time.Date(2026, 12, 19, 12, 15, 0, 0, time.UTC)
	if err := EnsureSchedule(now); err != nil {
		t.Fatal(err)
	}
	if err := EnsureSchedule(now.Add(2 * time.Hour)); err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range events.List(auth.MicroID) {
		if e.ID == ScheduleID {
			n++
			if e.Kind != ScheduleKind || !e.When.Equal(now.Truncate(time.Hour).Add(time.Hour)) {
				t.Fatalf("schedule reset: %+v", e)
			}
		}
	}
	if n != 1 {
		t.Fatalf("expected one schedule: %d", n)
	}
}
func TestInterruptedReviewIsNotPaidAgain(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	now := time.Now().UTC()
	c := event.PublicationContent{Kind: "app", ID: "interrupted-app", Owner: "owner", Revision: "1"}
	if err := edit(func(s *store) bool {
		add(s, c, false, now)
		v := s.Reviews[key(c)]
		v.Status = "reviewing"
		v.Attempts = 1
		s.Reviews[v.Key] = v
		return true
	}); err != nil {
		t.Fatal(err)
	}
	if err := drain(now, runner{canAsk: func() bool { t.Fatal("model retried"); return true }}); err != nil {
		t.Fatal(err)
	}
	_, rows, err := Snapshot()
	if err != nil || len(rows) != 1 || rows[0].Status != "manual" {
		t.Fatalf("interrupted review lost: %v %+v", err, rows)
	}
}

func TestAppClearancePersistsWithoutReclassifying(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	now := time.Date(2030, 1, 1, 10, 0, 0, 0, time.UTC)
	c := event.PublicationContent{Kind: "app", ID: "approval-decision-test", Owner: "owner", Revision: "revision", Text: "Useful app"}
	if err := edit(func(s *store) bool { return add(s, c, false, now) }); err != nil {
		t.Fatal(err)
	}
	calls, approvals := 0, 0
	r := runner{canAsk: func() bool { return true }, classify: func(string, string) (string, error) { calls++; return "OK", nil },
		current: func(Review) (event.PublicationContent, bool) { return c, true },
		approve: func(event.PublicationContent) (bool, error) {
			approvals++
			if approvals == 1 {
				return false, fmt.Errorf("temporary storage error")
			}
			return true, nil
		},
		hide: func(event.PublicationContent, string) (bool, string, error) {
			t.Fatal("positive decision hid content")
			return false, "", nil
		}}
	if err := drain(now, r); err == nil {
		t.Fatal("expected durable approval failure")
	}
	if err := drain(now.Add(time.Hour), r); err != nil {
		t.Fatal(err)
	}
	_, rows, err := Snapshot()
	if err != nil || len(rows) != 1 || rows[0].Status != "cleared" || calls != 1 || approvals != 2 {
		t.Fatalf("decision not resumed exactly: %+v %v calls=%d approvals=%d", rows, err, calls, approvals)
	}
}

func TestEveryPublicKindRecordsExplicitNoticeState(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	now := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	for _, kind := range []string{"post", "comment", "social", "app"} {
		c := event.PublicationContent{Kind: kind, ID: "visibility-" + kind, Owner: "owner-" + kind, Revision: "r1"}
		if err := recordVisibility(event.Record{Type: event.ContentHidden, Service: kind, Account: "operator", Resource: c.ID, Version: c.Revision}, c, now); err != nil {
			t.Fatal(err)
		}
	}
	_, rows, err := Snapshot()
	if err != nil || len(rows) != 4 {
		t.Fatalf("visibility queue: %v %+v", err, rows)
	}
	for _, row := range rows {
		if row.Status != "notice" || row.Notice != noticeHidden || row.NoticeStatus != "pending" {
			t.Fatalf("%s visibility state not explicit: %+v", row.Kind, row)
		}
	}
}

func TestVisibilityEventCannotChangeNewerRevision(t *testing.T) {
	current := event.PublicationContent{Kind: "app", ID: "same-public-id", Owner: "owner", Revision: "r2"}
	if currentVisibilityRevision(event.Record{Type: event.ContentRestored, Service: "app", Resource: current.ID, Version: "r1"}, current) {
		t.Fatal("stale restore event applied to a newer app revision")
	}
	if !currentVisibilityRevision(event.Record{Type: event.ContentHidden, Service: "app", Resource: current.ID, Version: current.Revision}, current) {
		t.Fatal("current visibility event was rejected")
	}
	if !currentVisibilityRevision(event.Record{Type: event.ContentHidden, Service: "app", Resource: current.ID}, current) {
		t.Fatal("legacy unversioned visibility event was rejected")
	}
}

func TestLegacyNoticeKeepsOriginalMessageID(t *testing.T) {
	r := Review{Key: "legacy-review-key", Notice: "", NoticeID: ""}
	want := "<modbot.legacy-review-key@" + mail.ConfiguredDomain() + ">"
	if got := noticeMessageID(r); got != want {
		t.Fatalf("legacy retry identity changed: got %q want %q", got, want)
	}
}

func TestVisibilityEventsCannotRewindRestoration(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	now := time.Date(2026, 12, 20, 11, 0, 0, 0, time.UTC)
	c := event.PublicationContent{Kind: "app", ID: "ordered-app", Owner: "owner", Revision: "r1"}
	hidden := event.Record{Type: event.ContentHidden, Service: c.Kind, Account: "operator", Resource: c.ID, Version: c.Revision, Correlation: "1"}
	restored := event.Record{Type: event.ContentRestored, Service: c.Kind, Account: "operator", Resource: c.ID, Version: c.Revision, Correlation: "2"}
	if err := recordVisibility(hidden, c, now); err != nil {
		t.Fatal(err)
	}
	if err := recordVisibility(restored, c, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	_, rows, err := Snapshot()
	if err != nil || len(rows) != 1 {
		t.Fatalf("restoration state: %v %+v", err, rows)
	}
	restoredID := rows[0].NoticeID
	if rows[0].Notice != noticeRestored || rows[0].Transition != "2" || restoredID == "" {
		t.Fatalf("newest transition not recorded: %+v", rows[0])
	}
	// A delayed older hide and a replay of the current restore are both no-ops.
	if err := recordVisibility(hidden, c, now.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := recordVisibility(restored, c, now.Add(3*time.Minute)); err != nil {
		t.Fatal(err)
	}
	_, rows, err = Snapshot()
	if err != nil || len(rows) != 1 || rows[0].Notice != noticeRestored || rows[0].Transition != "2" || rows[0].NoticeID != restoredID {
		t.Fatalf("delayed event rewound or duplicated restoration: %v %+v", err, rows)
	}
	newHide := event.Record{Type: event.ContentHidden, Service: c.Kind, Account: "system:community-reports", Resource: c.ID, Version: c.Revision, Correlation: "3"}
	if err := recordVisibility(newHide, c, now.Add(4*time.Minute)); err != nil {
		t.Fatal(err)
	}
	_, rows, err = Snapshot()
	if err != nil || len(rows) != 1 || rows[0].Notice != noticeHidden || rows[0].Transition != "3" || rows[0].Verdict != "COMMUNITY_REPORTS" {
		t.Fatalf("new hide retained an older transition reason: %v %+v", err, rows)
	}
}

func TestThresholdReportWaitsForCorrelatedHideFact(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	c := event.PublicationContent{Kind: "post", ID: "threshold-post", Owner: "threshold-owner", Revision: "r1", Text: "A public post reported by three distinct accounts."}
	if _, err := flag.AdminFlagRevisionTransition(c.Kind, c.ID, c.Revision, "system:moderation"); err != nil {
		t.Fatal(err)
	}
	report := event.Record{Type: event.ContentReported, Service: c.Kind, Account: "threshold-reporter-3", Resource: c.ID}
	if err := ingestPublication(report, c); err != nil {
		t.Fatal(err)
	}
	_, rows, err := Snapshot()
	if err != nil || len(rows) != 1 || rows[0].NoticeID != "" {
		t.Fatalf("report allocated a competing notice identity: %v %+v", err, rows)
	}
	hidden := event.Record{Type: event.ContentHidden, Service: c.Kind, Account: "system:community-reports", Resource: c.ID, Correlation: "1"}
	if err := ingestPublication(hidden, c); err != nil {
		t.Fatal(err)
	}
	_, rows, err = Snapshot()
	if err != nil || len(rows) != 1 || rows[0].Notice != noticeHidden || rows[0].Transition != "1" || rows[0].NoticeID == "" || rows[0].Verdict != "COMMUNITY_REPORTS" {
		t.Fatalf("correlated hide did not own the notice: %v %+v", err, rows)
	}
}
