package home

import (
	"mu/agent"
	"mu/internal/auth"
	"mu/internal/thread"
	"mu/service/apps"
	"mu/service/tasks"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestHomeOverviewIsPrivateAndDoesNotRepeatDailyBrief(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	owner := "home-overview-owner"
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true, Pinned: []string{}})
	defer auth.RemoveAccountForTest(owner)
	sess, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	th := thread.Open(owner, "mail", "morning-brief")
	thread.Add(thread.Message{Account: owner, Thread: th.ID, To: owner + "+brief@example.test", Text: "Today’s scheduled brief. Detailed news and market information. Detailed news and market information. Detailed news and market information. Detailed news and market information. Detailed news and market information. Detailed news and market information. Detailed news and market information. Detailed news and market information. Detailed news and market information. Detailed news and market information.  The end of the daily brief.", At: time.Now()})
	chat := thread.Open(owner, thread.WebClient, "project")
	thread.Name(owner, chat.ID, "My little app")
	thread.MarkSeen(owner, chat.ID)
	foreign := thread.Open("home-other-owner", thread.WebClient, "foreign")
	thread.Name("home-other-owner", foreign.ID, "Foreign secret")
	thread.MarkSeen("home-other-owner", foreign.ID)
	for _, path := range []string{"/home", "/home?view=overview"} {
		r := httptest.NewRequest("GET", path, nil)
		r.AddCookie(&http.Cookie{Name: "session", Value: sess.Token})
		w := httptest.NewRecorder()
		Handler(w, r)
		body := w.Body.String()
		if w.Code != 200 || strings.Contains(body, "The end of the daily brief.") || strings.Contains(body, "Foreign secret") {
			t.Fatalf("incorrect overview at %s: %d", path, w.Code)
		}
		if path != "/home" && (strings.Contains(body, "My little app") || !strings.Contains(body, "home-agents")) {
			t.Fatal("overview must show agents rather than individual conversations")
		}
		if strings.Contains(body, "home-todo-title") {
			t.Fatal("removed Todo card rendered on Home")
		}
		if path == "/home" {
			if !strings.Contains(body, "home-inbox-preview") || !strings.Contains(body, "home-events-card") {
				t.Fatal("missing Upcoming or Inbox preview")
			}
			for _, gone := range []string{"home-agents", "home-overview-content"} {
				if strings.Contains(body, gone) {
					t.Fatalf("launcher contains dashboard: %s", gone)
				}
			}
			if !strings.Contains(body, `aria-label="@Micro conversation"`) || !strings.Contains(body, "data-home-prompt") ||
				strings.Contains(body, "<h2>Ask Micro</h2>") || !strings.Contains(body, `href="/inbox?view=chats">All chats</a>`) {
				t.Fatal("missing accessible Home composer or chat history link, or redundant prompt heading")
			}
			for _, want := range []string{`data-home-root="true"`, `aria-label="Open @Micro conversation"`, `aria-label="Main navigation"`} {
				if !strings.Contains(body, want) {
					t.Fatalf("missing %q", want)
				}
			}
		}
	}
	w := httptest.NewRecorder()
	Handler(w, httptest.NewRequest("GET", "/home?view=overview", nil))
	if w.Code != 303 || !strings.HasPrefix(w.Header().Get("Location"), "/login") {
		t.Fatal("private overview unprotected")
	}
}

func TestActivityRetainsFailedScheduledRuns(t *testing.T) {
	owner := "home-failed-schedule"
	run, err := tasks.RecordOccurrence(owner, "Evening Digest", time.Now(), tasks.Occurrence{Key: "failed-evening", Schedule: "evening", State: "done", Failure: "Could not deliver"}, "")
	if err != nil {
		t.Fatal(err)
	}
	rows := recentActivity(owner)
	if len(rows) != 1 || rows[0].Status != tasks.StatusFailed || !strings.Contains(rows[0].URL, run.ID) {
		t.Fatalf("missing scheduled failure: %+v", rows)
	}
	if err := tasks.ArchiveTask(owner, run.ID, true); err != nil {
		t.Fatal(err)
	}
	if len(recentActivity(owner)) != 0 {
		t.Fatal("dismissed failure remains in activity")
	}
	notice := thread.Open(owner, "mail", "failure-notice")
	thread.Add(thread.Message{Account: owner, Thread: notice.ID, Role: thread.RoleAgent, Text: "Could not deliver", Ref: "failed-digest-notice"})
	if err := tasks.ArchiveTask(owner, run.ID, false); err != nil {
		t.Fatal(err)
	}
	_, err = tasks.RecordOccurrence(owner, "Evening Digest", time.Now(), tasks.Occurrence{Key: "failed-evening", Schedule: "evening", State: "done", Failure: "Could not deliver", MessageID: "failed-digest-notice"}, "")
	if err != nil {
		t.Fatal(err)
	}
	rows = recentActivity(owner)
	if len(rows) != 1 || rows[0].ID != notice.ID || rows[0].Status != tasks.StatusFailed {
		t.Fatalf("failure duplicates notification: %+v", rows)
	}

}

func TestKidsHome(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "kids-home-owner"
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true})
	defer auth.RemoveAccountForTest(owner)
	sess, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/home?view=kids", nil)
	r.AddCookie(&http.Cookie{Name: "session", Value: sess.Token})
	w := httptest.NewRecorder()
	Handler(w, r)
	body := w.Body.String()
	if w.Code != 200 || !strings.Contains(body, "data-kids-recent") || !strings.Contains(body, "Play and learn") || !strings.Contains(body, `id="page-title">Kids</h1>`) || !strings.Contains(body, `href="/home?view=kids" aria-current="page"`) || strings.Contains(body, `aria-label="Home views"`) {
		t.Fatal("missing Kids view")
	}
	for _, unwanted := range []string{"data-home-prompt", "home-inbox-preview", "data-home-recent", "home-events-card", "guest-news-title", `aria-label="Site information"`, `class="public-app-hub"`} {
		if strings.Contains(body, unwanted) {
			t.Errorf("unexpected %s on Kids", unwanted)
		}
	}
}

func TestKidsCatalogue(t *testing.T) {
	public := []*apps.App{
		{AuthorID: auth.OperatorID, Public: true, Tags: "kids", Slug: "maths"},
		{AuthorID: "asim", Public: true, Tags: "kids", Slug: "pattern-play", Installation: &apps.Installation{Managed: true, Placements: []string{"kids-feature"}}},
		{AuthorID: "other", Public: true, Tags: "kids", Slug: "untrusted"},
		{AuthorID: "asim", Public: true, Slug: "adult"},
		{AuthorID: "asim", Public: true, Tags: "kids", Slug: "paid", Price: 5},
		{AuthorID: "asim", Tags: "kids", Slug: "private"},
	}
	signedIn := KidsHTML(public, true)
	if !strings.Contains(signedIn, "/apps/pattern-play?widget=1") || strings.Contains(signedIn, "?raw=1") {
		t.Fatal("signed-in Kids player must use the personal widget bridge")
	}
	if !strings.Contains(signedIn, "<h3>Learning</h3>") || !strings.Contains(signedIn, "<h3>Explore</h3>") {
		t.Fatal("signed-in Kids should retain activity groups")
	}
	body := KidsHTML(public, false)
	if strings.Count(body, `class="launcher-grid"`) != 1 || strings.Count(body, `class="launcher-tile"`) != 2 {
		t.Fatal("guest Kids should show both activities in one grid")
	}
	for _, want := range []string{"/apps/maths", "/apps/pattern-play?raw=1"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %s", want)
		}
	}
	for _, unwanted := range []string{"<h3>Learning", "<h3>Explore", "data-kids-recent", "/apps/untrusted", "/apps/adult", "/apps/paid", "/apps/private"} {
		if strings.Contains(body, unwanted) {
			t.Errorf("unexpected %s", unwanted)
		}
	}
}

func TestGuestKidsDuplicateTitles(t *testing.T) {
	kids := func(slug, name string) *apps.App {
		return &apps.App{Slug: slug, Name: name, AuthorID: auth.OperatorID, Public: true, Tags: "kids"}
	}
	public := []*apps.App{
		kids("assistant", "Learning Companion"),
		kids("learning-companion", "Learning Companion"),
		kids("arabic-basics", "Arabic Basics"),
		kids("xyz-arabic-basics", "Arabic Basics"),
	}
	for range 2 {
		body := KidsHTML(public, false)
		if strings.Count(body, `class="launcher-tile"`) != 2 || !strings.Contains(body, `href="/apps/learning-companion" class="launcher-tile"`) || !strings.Contains(body, `href="/apps/arabic-basics" class="launcher-tile"`) || strings.Contains(body, "/apps/assistant") || strings.Contains(body, "/apps/xyz-arabic-basics") {
			t.Fatal(body)
		}
		public[0], public[1] = public[1], public[0]
		public[2], public[3] = public[3], public[2]
	}
	if strings.Count(KidsHTML(public, true), `class="launcher-tile"`) != 4 {
		t.Fatal("signed-in installs should remain available")
	}
}

func TestQuickAskRestoresOnlyOwnedMicroConversation(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "home-quick-ask"
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true, Admin: true})
	defer auth.RemoveAccountForTest(owner)
	sess, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	defer auth.EndSession(sess.Token)
	request := func(path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		r.AddCookie(&http.Cookie{Name: "session", Value: sess.Token})
		w := httptest.NewRecorder()
		Handler(w, r)
		return w
	}
	chat := thread.Open(owner, thread.WebClient, "quick-ask")
	thread.SetAgent(owner, chat.ID, agent.DefaultPlatformAgent)
	thread.Add(thread.Message{Account: owner, Thread: chat.ID, Role: thread.RolePerson, Text: "Plan a rail trip"})
	active := "/home?ask=" + chat.ID
	w := request(active)
	body := w.Body.String()
	for _, expected := range []string{`data-home-workspace`, `data-thread="` + chat.ID + `"`, `data-pending="true"`, `Plan a rail trip`, `href="/inbox?view=chats"`, `href="/agent/micro?session=` + chat.ID + `"`, `Continue in chat`, `Ask a new question`} {
		if w.Code != 200 || !strings.Contains(body, expected) {
			t.Fatalf("missing %s on resumed Home (%d)", expected, w.Code)
		}
	}
	thread.Add(thread.Message{Account: owner, Thread: chat.ID, Role: thread.RoleAgent, Text: "**Train times**"})
	w = request(active)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `data-pending="false"`) || !strings.Contains(w.Body.String(), "<strong>Train times</strong>") {
		t.Fatal("completed answer did not survive reload or retain markdown")
	}
	w = request("/home")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `data-root="true"`) || !strings.Contains(w.Body.String(), "@Micro") || strings.Contains(w.Body.String(), "Plan a rail trip") {
		t.Fatal("plain Home should render the persistent @Micro conversation, not an unrelated chat")
	}
	foreign := thread.Open("home-quick-foreign", thread.WebClient, "foreign")
	mail := thread.Open(owner, "mail", "private-mail")
	specialist := thread.Open(owner, thread.WebClient, "specialist")
	thread.SetAgent(owner, specialist.ID, "other-agent")
	for _, id := range []string{foreign.ID, mail.ID, specialist.ID, "missing"} {
		if w := request("/home?ask=" + id); w.Code != 404 {
			t.Fatalf("unexpected conversation at Home: %s, %d", id, w.Code)
		}
	}
}

func TestPublicTilesFeatureUsefulFreeCatalogueApps(t *testing.T) {
	makeApp := func(slug, name string) *apps.App {
		return &apps.App{Slug: slug, Name: name, AuthorID: auth.OperatorID, Public: true}
	}
	paid := makeApp("pdf-editor", "PDF Editor")
	paid.Cents = 10
	private := makeApp("focus-timer", "Focus Timer")
	private.Public = false
	unlisted := makeApp("image-resizer", "Image Resizer")
	unlisted.Unlisted = true
	community := makeApp("world-explorer", "World Explorer")
	community.AuthorID = "other"
	body := PublicTiles([]*apps.App{
		makeApp("legacy-whiteboard", "Whiteboard"), makeApp("whiteboard", "Whiteboard"),
		paid, private, unlisted, community,
		makeApp("kanban", "Kanban"), makeApp("meal-planner", "Meal Planner"),
		makeApp("shopping-list", "Shopping List"), makeApp("arabic-basics", "Arabic Basics"),
		makeApp("calculator", "Calculator"), makeApp("number-bonds", "Number Bonds"),
		makeApp("reading-practice", "Reading Practice"), makeApp("story-time", "Story Time"),
	})
	for _, slug := range []string{"whiteboard", "kanban", "meal-planner", "shopping-list", "arabic-basics"} {
		if !strings.Contains(body, `href="/apps/`+slug+`"`) {
			t.Errorf("missing curated app %s", slug)
		}
	}
	for _, slug := range []string{"legacy-whiteboard", "pdf-editor", "focus-timer", "image-resizer", "world-explorer", "calculator"} {
		if strings.Contains(body, `href="/apps/`+slug+`"`) {
			t.Errorf("unexpected app %s", slug)
		}
	}
	if strings.Count(body, `class="launcher-tile"`) != 8 {
		t.Fatal("public app selection must remain compact and fill from eligible fallbacks")
	}
}
