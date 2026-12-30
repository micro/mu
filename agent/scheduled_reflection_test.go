package agent

import (
	"context"
	"mu/internal/auth"
	"mu/service/blog"
	"mu/service/events"
	"strings"
	"testing"
	"time"
)

func TestEveningDigestMigrationPreservesConsentAndTime(t *testing.T) {
	const owner = "reflection-migration"
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true})
	defer auth.RemoveAccountForTest(owner)
	defer events.DeleteAll(owner)
	when := time.Now().Add(time.Hour)
	for _, paused := range []bool{false, true} {
		old := events.Event{ID: owner, Owner: owner, Kind: "research", Title: "Evening Reading: Islam", Prompt: "Islam", Paused: paused, When: when, Zone: "Europe/London", Repeat: "daily", Sequence: 7, MaxCredits: 6}
		if err := events.EditOwned(owner, func(records map[string]*events.Event) error { records[old.ID] = &old; return nil }); err != nil {
			t.Fatal(err)
		}
		configureScheduledAdvances()
		got := Research(owner)
		if got.Title != "Evening Digest" || got.Prompt != "Islam" || got.Paused != paused || !got.When.Equal(when) || got.Zone != old.Zone || got.Repeat != old.Repeat || got.Sequence != 8 || got.MaxCredits != 6 {
			t.Fatalf("migration changed schedule: %+v", got)
		}
		configureScheduledAdvances()
		if Research(owner).Sequence != 8 {
			t.Fatal("migration was not idempotent")
		}
	}
}

func TestEveningDigestUsesFreshPublicTopicPosts(t *testing.T) {
	at := time.Date(2026, 10, 13, 20, 30, 0, 0, time.UTC)
	post := func(id, tags string, age time.Duration) *blog.Post {
		return &blog.Post{ID: id, AuthorID: auth.MicroID, Title: id, Tags: tags, Content: "First paragraph for " + id + ".\n\nSecond paragraph.", CreatedAt: at.Add(-age)}
	}
	tech := post("tech", "opinion,tech", time.Hour)
	world := post("world", "digest", time.Hour)
	private := post("private", "opinion,tech", time.Minute)
	private.Private = true
	foreign := post("foreign", "opinion,tech", time.Minute)
	foreign.AuthorID = "other"
	posts := []*blog.Post{post("stale", "opinion,tech", 25*time.Hour), tech, world, private, foreign, post("future", "opinion,tech", -time.Hour), post("older-tech", "opinion,tech", 2*time.Hour), post("finance", "opinion,finance", time.Hour)}
	text, err := renderEveningDigest(posts, "", at, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	lead, _, found := strings.Cut(text, "## Tomorrow")
	if !found || !strings.Contains(lead, "## Brief") || !strings.Contains(lead, "First paragraph for world.") || strings.Count(text, "First paragraph for world.") != 1 || !strings.Contains(lead, "First paragraph for tech.") {
		t.Fatal(text)
	}
	for _, want := range []string{"First paragraph for tech.", "id=tech", "id=world", "id=finance"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q: %s", want, text)
		}
	}
	for _, bad := range []string{"private", "foreign", "stale", "future", "older-tech"} {
		if strings.Contains(text, bad) {
			t.Errorf("leaked %s", bad)
		}
	}
	text, err = renderEveningDigest(posts, "Tech", at, "", nil)
	if err != nil || !strings.Contains(text, "id=tech") || strings.Contains(text, "id=world") || strings.Contains(text, "id=finance") || strings.Contains(text, "Second paragraph") {
		t.Fatalf("topic digest: %s %v", text, err)
	}
	text, err = renderEveningDigest(posts, "Islam", at, "", nil)
	if err != nil || !strings.Contains(text, "No new Islam digests") {
		t.Fatalf("empty topic: %s %v", text, err)
	}
}

func TestDigestExcerptDoesNotCutMarkdownLinks(t *testing.T) {
	content := "Markets rallied. [Dow rose 500 points](https://www.cnbc.com/2026/10/16/markets.html) after trading."
	excerpt := digestParagraph(content)
	if strings.Contains(excerpt, "https:") || strings.Contains(excerpt, "[Dow") || !strings.Contains(excerpt, "Dow rose 500") {
		t.Fatalf("broken link in excerpt: %s", excerpt)
	}
}

func TestEveningDigestUsesLocalCalendarDayAndLabelsRoundup(t *testing.T) {
	zone, err := time.LoadLocation("Europe/London")
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 10, 16, 20, 0, 0, 0, zone)
	posts := []*blog.Post{
		{ID: "yesterday", AuthorID: auth.MicroID, Tags: "opinion,tech", Content: "Yesterday only.", CreatedAt: time.Date(2026, 10, 15, 23, 30, 0, 0, zone)},
		{ID: "morning", AuthorID: auth.MicroID, Tags: "digest", Content: "Thursday's trading ended lower.", CreatedAt: time.Date(2026, 10, 16, 6, 0, 0, 0, zone)},
	}
	result, err := renderEveningDigest(posts, "", at, "", nil)
	if err != nil || strings.Contains(result, "Yesterday only") || !strings.Contains(result, "Published Friday 16 October, 06:00 BST") || !strings.Contains(result, "Thursday’s trading") {
		t.Fatalf("incorrect date handling: %s (%v)", result, err)
	}
}

func TestBreakRenamePreservesSchedule(t *testing.T) {
	const owner = "break-rename"
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true})
	defer auth.RemoveAccountForTest(owner)
	defer events.DeleteAll(owner)
	when := time.Now().Add(time.Hour)
	old := events.Event{ID: "break", Owner: owner, Kind: "moment", Title: "Take a moment", When: when, Zone: "Europe/London", Repeat: "weekdays", Paused: true, Sequence: 7, Advance: scheduledAdvance("moment")}
	if err := events.EditOwned(owner, func(records map[string]*events.Event) error { records[old.ID] = &old; return nil }); err != nil {
		t.Fatal(err)
	}
	configureScheduledAdvances()
	got := Moment(owner)
	if got.Title != "Take a break" || !got.When.Equal(when) || !got.Paused || got.Zone != old.Zone || got.Repeat != old.Repeat || got.Sequence != 8 {
		t.Fatalf("changed schedule: %+v", got)
	}
	configureScheduledAdvances()
	if Moment(owner).Sequence != 8 {
		t.Fatal("rename repeated")
	}
}

func TestEveningDigestIsCompactWithoutDocumentTitle(t *testing.T) {
	at := time.Date(2026, 11, 1, 20, 0, 0, 0, time.UTC)
	var posts []*blog.Post
	for _, topic := range []string{"world", "tech", "finance", "uk", "islam", "science"} {
		posts = append(posts, &blog.Post{ID: topic, AuthorID: auth.MicroID, Title: topic, Tags: "opinion," + topic, Content: strings.Repeat("word ", 100), CreatedAt: at})
	}
	result, err := renderEveningDigest(posts, "", at, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.HasPrefix(result, "#") || strings.Contains(result, "# Evening Digest") || strings.Count(result, "- **[") != 4 || len(strings.Fields(result)) > 180 {
		t.Fatal("digest should contain four short linked previews, without a large title", result)
	}
	if !strings.HasPrefix(result, "Sunday, 1 November 2026") {
		t.Fatal(result)
	}
}

func TestDigestPreviewStopsAtCompleteSentence(t *testing.T) {
	got := digestParagraph("A complete opening sentence. " + strings.Repeat("additional ", 60))
	if got != "A complete opening sentence." {
		t.Fatal(got)
	}
	if got := digestParagraph(strings.Repeat("long ", 60) + "sentence."); got != "" {
		t.Fatal("incomplete preview", got)
	}
	at := time.Now()
	got, err := renderEveningDigest([]*blog.Post{{ID: "long", Title: "Read this story", AuthorID: auth.MicroID, Tags: "opinion,tech", CreatedAt: at, Content: strings.Repeat("long ", 60) + "sentence."}}, "", at, "", nil)
	if err != nil || !strings.Contains(got, "Read this story") || strings.Contains(got, "** —") || strings.Contains(got, "…") {
		t.Fatal(got, err)
	}
}

func TestEveningDigestUsesOwnersTomorrowCalendarAcrossDST(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	zone, err := time.LoadLocation("Europe/London")
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 3, 28, 20, 30, 0, 0, zone)
	start := time.Date(2026, 3, 29, 0, 0, 0, 0, zone)
	end := start.AddDate(0, 0, 1)
	const owner, other = "evening-calendar-owner", "evening-calendar-other"
	t.Cleanup(func() { events.DeleteAll(owner); events.DeleteAll(other) })
	// The next recurring reminder is tonight. Its tomorrow occurrence must
	// nevertheless be shown at the same local time after the clock change.
	next := time.Date(2026, 3, 28, 22, 0, 0, 0, zone)
	local := []*events.Event{
		{ID: "evening-repeat", Owner: owner, Title: "Evening walk", When: next, Zone: zone.String(), Repeat: "daily"},
		{ID: "evening-breakfast", Owner: owner, Title: "Breakfast", When: time.Date(2026, 3, 29, 9, 0, 0, 0, zone)},
		{ID: "evening-automated", Owner: owner, Title: "Automation", Kind: "brief", When: start.Add(time.Hour)},
		{ID: "evening-prompt", Owner: owner, Title: "Scheduled model task", Prompt: "summarise", When: start.Add(time.Hour)},
		{ID: "evening-paused", Owner: owner, Title: "Paused reminder", Paused: true, When: start.Add(time.Hour)},
		{ID: "evening-fired", Owner: owner, Title: "Fired reminder", Fired: true, When: start.Add(time.Hour)},
		{ID: "evening-end", Owner: owner, Title: "Finishes at midnight", When: start.Add(-30 * time.Minute)},
		{ID: "evening-after", Owner: owner, Title: "Following day", When: end},
	}
	if err := events.EditOwned(owner, func(records map[string]*events.Event) error {
		for _, e := range local {
			records[e.ID] = e
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := events.EditOwned(other, func(records map[string]*events.Event) error {
		records["evening-other"] = &events.Event{ID: "evening-other", Owner: other, Title: "Another account's private event", When: start.Add(time.Hour)}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	oldFetch := events.ExternalEntries
	t.Cleanup(func() { events.ExternalEntries = oldFetch })
	events.ExternalEntries = func(id string, from, to time.Time, limit int) []events.External {
		if id != owner || !from.Equal(start) || !to.Equal(end) || to.Sub(from) != 23*time.Hour || limit != 30 {
			t.Errorf("wrong owner or local day window: %s %v to %v, limit %d", id, from, to, limit)
		}
		breakfast := local[1].When
		return []events.External{
			{Title: "Breakfast", UID: local[1].ID + "@mu", Start: breakfast, End: breakfast.Add(30 * time.Minute)},
			{Title: "Family birthday", Start: start, End: end, AllDay: true},
			{Title: "Call with Sam", Start: time.Date(2026, 3, 29, 14, 0, 0, 0, zone), End: time.Date(2026, 3, 29, 15, 0, 0, 0, zone)},
			{Title: "Yesterday only", Start: start.Add(-time.Hour), End: start},
			{Title: "Not tomorrow", Start: end, End: end.Add(time.Hour)},
		}
	}
	got, err := eveningDigest(context.Background(), &events.Event{Owner: owner, Zone: zone.String(), Prompt: "Islam"}, at.UTC(), "Asim")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Good evening, Asim.", "4 events visible for tomorrow", "## Tomorrow — Sunday, 29 March", "All day — Family birthday", "09:00 — Breakfast", "14:00 — Call with Sam", "22:00 — Evening walk", "/events"}
	last := -1
	for _, value := range want {
		i := strings.Index(got, value)
		if i <= last {
			t.Fatalf("missing or unordered %q in %s", value, got)
		}
		last = i
	}
	if strings.Count(got, "Breakfast") != 1 {
		t.Fatal("local calendar copy was duplicated", got)
	}
	for _, bad := range []string{"Automation", "Scheduled model task", "Paused reminder", "Fired reminder", "Finishes at midnight", "Following day", "Another account", "Yesterday only", "Not tomorrow"} {
		if strings.Contains(got, bad) {
			t.Fatalf("unexpected %q in %s", bad, got)
		}
	}
	for _, e := range events.List(owner) {
		if e.ID == "evening-repeat" && !e.When.Equal(next) {
			t.Fatal("digest changed the recurring schedule")
		}
	}
}

func TestEveningDigestKeepsCalendarCalmAndBounded(t *testing.T) {
	at := time.Date(2026, 12, 16, 20, 30, 0, 0, time.UTC)
	got, err := renderEveningDigest(nil, "", at, "", nil)
	if err != nil || !strings.Contains(got, "Good evening.") || !strings.Contains(got, "No events are visible") || strings.Contains(got, "free tomorrow") {
		t.Fatal(got, err)
	}
	rows := []string{"08:00 — **literal title**", "09:00 — One", "10:00 — Two", "11:00 — Three", "12:00 — Four", "13:00 — Five", "14:00 — Not in preview"}
	post := &blog.Post{ID: "reading", Title: "A thoughtful read", AuthorID: auth.MicroID, Tags: "opinion,islam", Content: "A useful reflection.", CreatedAt: at}
	got, err = renderEveningDigest([]*blog.Post{post}, "Islam", at, "Asim", rows)
	if err != nil || !strings.Contains(got, "7 events visible for tomorrow") || !strings.Contains(got, "View more events") || strings.Contains(got, "Not in preview") || !strings.Contains(got, `\*\*literal title\*\*`) || strings.Index(got, "Tomorrow —") >= strings.Index(got, "Further reading") {
		t.Fatal(got, err)
	}
}

func TestEveningAgendaAllDayUsesCalendarDateNotServerMidnight(t *testing.T) {
	zone, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	day := time.Date(2026, 12, 17, 0, 0, 0, 0, zone)
	start := time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)
	got := briefAgendaLines(nil, []events.External{
		{Title: "Previous day", Start: start.AddDate(0, 0, -1), End: start, AllDay: true},
		{Title: "Tomorrow's all-day event", Start: start, End: start.AddDate(0, 0, 1), AllDay: true},
		{Title: "Following day", Start: start.AddDate(0, 0, 1), End: start.AddDate(0, 0, 2), AllDay: true},
	}, day, day.AddDate(0, 0, 1), true)
	if len(got) != 1 || got[0] != "All day — Tomorrow's all-day event" {
		t.Fatal(got)
	}
}
