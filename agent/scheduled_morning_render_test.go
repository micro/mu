package agent

import (
	"mu/internal/app"
	"mu/service/events"
	"mu/service/markets"
	"mu/service/prayer"
	"strings"
	"testing"
	"time"
)

func TestBriefRendererOwnsStructure(t *testing.T) {
	off := false
	e := &events.Event{Zone: "Europe/London", WorldNews: &off}
	c := BriefContent{Overview: "Today at a glance.", Weather: []BriefItem{{Text: "Mild today at 14°C."}}, Day: []BriefItem{{Text: "Meeting\n## Surprise", URL: "javascript:alert(1)"}}, Headlines: []BriefItem{{Text: "Hidden news"}}, Priorities: []BriefItem{{Text: "Hidden plan"}}}
	result := renderMorningBrief(c, "Asim", e, time.Date(2026, 9, 27, 23, 30, 0, 0, time.UTC), "A verse.", false)
	if strings.Contains(result, "\n## Surprise") || strings.Contains(result, "javascript:") || strings.Contains(result, "Hidden") {
		t.Fatal(result)
	}
	if !strings.Contains(result, "Monday, 28 September 2026") {
		t.Fatal("timezone lost", result)
	}
	previous := -1
	for _, heading := range []string{"Good morning, Asim.", "It’s Monday, 28 September 2026.", "Mild today at 14°C.", "## Brief", "## Upcoming", "A verse."} {
		position := strings.Index(result, heading)
		if position <= previous {
			t.Fatal(result)
		}
		previous = position
	}
}

func TestMorningMarketsPreserveFreshness(t *testing.T) {
	now := time.Date(2026, 9, 29, 6, 0, 0, 0, time.UTC)
	items := briefMarketItems(map[string]markets.PriceData{
		"BTC":  {Price: 65000, Change24h: -2.5, UpdatedAt: now.Add(-time.Minute), Source: "provider"},
		"GOLD": {Price: 2500, UpdatedAt: now.Add(-24 * time.Hour)},
		"GBP":  {Price: 1.3},
		"ETH":  {Price: 2500, UpdatedAt: now.Add(time.Hour)},
	}, now)
	if len(items) != 2 || items[0].Title != "BTC" || items[1].Title != "GOLD" {
		t.Fatalf("unexpected market rows: %+v", items)
	}
	result := renderMorningBrief(BriefContent{Markets: items}, "", &events.Event{Zone: "UTC"}, now, "", false)
	for _, want := range []string{"- **BTC** — $65000.00 (-2.50%)", "- **GOLD** — $2500.00 (+0.00%) — as of 28 Sep, 06:00 UTC"} {
		if !strings.Contains(result, want) {
			t.Fatalf("missing %q: %s", want, result)
		}
	}
	if strings.Contains(items[0].Text, "as of") {
		t.Fatal("fresh quote marked as old")
	}
}

func TestMorningMarketsRenderEveryAssetInOrder(t *testing.T) {
	now := time.Now().UTC()
	symbols := []string{"BTC", "ETH", "GOLD", "OIL", "GBP", "EUR", "AAPL", "MSFT"}
	prices := map[string]markets.PriceData{}
	for _, symbol := range symbols {
		prices[symbol] = markets.PriceData{Price: 1.34604, Change24h: 0.38, UpdatedAt: now}
	}
	items := briefMarketItems(prices, now)
	result := renderMorningBrief(BriefContent{Markets: items}, "", &events.Event{Zone: "UTC"}, now, "", false)
	previous := -1
	for _, symbol := range symbols {
		needle := "\n- **" + symbol + "** — "
		position := strings.Index(result, needle)
		if position <= previous || strings.Count(result, needle) != 1 {
			t.Fatalf("missing, repeated or unordered %s: %s", symbol, result)
		}
		previous = position
	}
	if !strings.Contains(result, "- **GBP** — $1.34604 (+0.38%)") {
		t.Fatal("currency precision lost", result)
	}
	if len(briefMarketItems(nil, now)) != 0 {
		t.Fatal("invented market rows without quotes")
	}
}

func TestMorningFeedOrder(t *testing.T) {
	c, err := parseBriefContent(`{"overview":"A busy day.","travel":[{"text":"TfL delays"}],"prayer":[{"text":"Fajr"}],"headlines":[{"text":"News"}]}`, []BriefItem{{Text: "Quotes"}})
	if err != nil {
		t.Fatal(err)
	}
	c.feed = morningFeed{
		post:  morningCard{Title: "Latest post", URL: "https://micro.mu/blog/post?id=1", Summary: "An opening paragraph explaining the article.", Published: time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)},
		image: morningCard{Title: "Landscape", URL: "https://micro.mu/images", Preview: "/images/file/123"},
		video: morningCard{Title: "Watch", URL: "https://micro.mu/video?id=abc", Preview: "https://micro.mu/video/thumb?id=abc"},
	}
	got := renderMorningBrief(c, "", &events.Event{Zone: "UTC"}, time.Now(), "Closing verse.", false)
	last := -1
	for _, h := range []string{"Brief", "Upcoming", "Headlines", "Markets", "Blog", "Image", "Video"} {
		pos := strings.Index(got, "## "+h)
		if pos <= last {
			t.Fatal(got)
		}
		last = pos
	}
	if strings.Contains(got, "TfL") || strings.Contains(got, "Fajr") || strings.Count(got, "\n## ") != 7 {
		t.Fatal(got)
	}
	if !strings.Contains(got, "Published 19 December 2026.\n\nAn opening paragraph explaining the article.") {
		t.Fatal("missing blog context", got)
	}
	if !strings.HasSuffix(got, "Closing verse.") {
		t.Fatal(got)
	}
	html := app.RenderString(got)
	if !strings.Contains(html, `class="morning-brief"`) || strings.Count(html, `<img width="440"`) != 2 {
		t.Fatal(html)
	}
	if strings.Contains(app.RenderString("Good morning."), "morning-brief") {
		t.Fatal("unrelated greeting styled as a brief")
	}
	if strings.Count(html, "<img ") != 2 || !strings.Contains(html, `href="https://micro.mu/blog/post?id=1"`) || !strings.Contains(html, `href="https://micro.mu/video?id=abc"`) {
		t.Fatal(html)
	}
}

func TestMorningReminderQuotesDatedVerse(t *testing.T) {
	const date = "2026-10-19"
	d := &prayer.ReminderData{Date: date, Message: "Exact daily reflection.", Verse: "A long verse", Hadith: "A long hadith", Name: "A long name"}
	result := morningReminder(d, date)
	if !strings.Contains(result, d.Verse) || !strings.Contains(result, "/prayer?date="+date+")") {
		t.Fatal(result)
	}
	html := app.RenderString("Good morning.\n\nIt’s Monday.\n\n## Upcoming\n\n" + result + "\n\n[Manage your brief and plan](/work)")
	if !strings.Contains(html, "/prayer?date="+date) || !strings.Contains(html, "<hr") {
		t.Fatal(html)
	}
	for _, unwanted := range []string{d.Message, d.Hadith, d.Name} {
		if strings.Contains(result, unwanted) {
			t.Fatal("brief lengthened", result)
		}
	}
	if morningReminder(d, "2026-10-20") != "" {
		t.Fatal("stale reminder accepted")
	}
}

func TestMorningBriefLinksSourcesInline(t *testing.T) {
	c := BriefContent{
		Day:       []BriefItem{{Text: "09:00 meeting", URL: "https://micro.mu/events"}, {Text: "14:00 appointment", URL: "https://micro.mu/events"}},
		Headlines: []BriefItem{{Title: "Rail service resumes", Text: "Repairs finished overnight.", URL: "https://example.com/rail"}},
	}
	result := renderMorningBrief(c, "", &events.Event{Zone: "UTC"}, time.Now(), "", false)
	if strings.Contains(result, "[Source]") || !strings.Contains(result, "### [Rail service resumes](<https://example.com/rail>)\n\nRepairs finished overnight.") {
		t.Fatal(result)
	}
	rendered := app.RenderString(result)
	if !strings.Contains(rendered, "<h3") || !strings.Contains(rendered, "<p>Repairs finished overnight.</p>") || !strings.Contains(rendered, `href="https://example.com/rail"`) {
		t.Fatal("rendered hierarchy lost", rendered)
	}
	mail := app.RenderBriefMail(result, "https://micro.mu")
	if strings.Contains(mail, "text-decoration:underline") || !strings.Contains(mail, "text-decoration:none") || !strings.Contains(mail, "Repairs finished overnight.") || !strings.Contains(mail, "<h3 style=") {
		t.Fatal("email loses reading hierarchy", mail)
	}
	if strings.Contains(result, "Sources:") || strings.Contains(result, "https://micro.mu/events") {
		t.Fatal(result)
	}
}

func TestBriefOmitsEmptyOptionalSections(t *testing.T) {
	c := BriefContent{Weather: []BriefItem{{Text: "  "}}, Priorities: []BriefItem{{Text: ""}}}
	got := renderMorningBrief(c, "", &events.Event{Zone: "UTC"}, time.Now(), "", true)
	for _, heading := range []string{"## Weather", "## Travel", "## Prayer times", "## Headlines", "## Markets", "## One small step", "## Blog", "## Image", "## Video"} {
		if strings.Contains(got, heading) {
			t.Fatal("empty section", got)
		}
	}
	if !strings.Contains(got, "may not include all your commitments") {
		t.Fatal("missing important availability notice", got)
	}
}

func TestMorningOverviewPrecedesDetails(t *testing.T) {
	content, err := parseBriefContent(`{"overview":"Rail services have resumed after overnight repairs. Rain is expected before your afternoon appointment.","day":[{"text":"Appointment at 14:00"}],"prayer":[{"title":"Prayer times","text":"Invented times"}]}`, nil)
	if err != nil {
		t.Fatal(err)
	}
	result := renderMorningBrief(content, "Asim", &events.Event{Zone: "UTC"}, time.Now(), "", false)
	heading := strings.Index(result, "## Brief")
	day := strings.Index(result, "## Upcoming")
	if heading < 0 || heading > day || !strings.Contains(result, "## Brief\n\n"+content.Overview+"\n") {
		t.Fatal("missing overview paragraph", result)
	}
	content.Overview = "Text\n## Injected <script>"
	result = renderMorningBrief(content, "", &events.Event{Zone: "UTC"}, time.Now(), "", false)
	if strings.Contains(result, "\n## Injected") || strings.Contains(result, "<script>") {
		t.Fatal("overview injected structure", result)
	}
}

func TestMorningOverviewFallsBackToGroundedFacts(t *testing.T) {
	content := BriefContent{
		Day:       []BriefItem{{Text: "09:00 Breakfast"}},
		Headlines: []BriefItem{{Title: "Rail service resumes", Text: "Repairs finished overnight.", URL: "https://example.com/rail"}},
	}

	got := renderMorningBrief(content, "", &events.Event{Zone: "UTC"}, time.Now(), "", false)
	if !strings.Contains(got, "## Brief\n\nRail service resumes. Repairs finished overnight.") {
		t.Fatal(got)
	}
	off := false
	got = renderMorningBrief(content, "", &events.Event{Zone: "UTC", WorldNews: &off}, time.Now(), "", false)
	if strings.Contains(got, "Rail service resumes") || strings.Contains(got, "## Brief") {
		t.Fatal("news preference not respected", got)
	}
}

func TestMorningOverviewStaysConciseWithoutClipping(t *testing.T) {
	long := strings.Repeat("Unrelated detail. ", 30)
	content := BriefContent{
		Overview: long,
		Day:      []BriefItem{{Text: "09:00 Breakfast"}},
		Headlines: []BriefItem{
			{Title: "Rail service resumes", Text: strings.Repeat("Very long context. ", 30)},
			{Title: "Another story", Text: "Extra context."},
		},
		Markets: []BriefItem{{Title: "BTC", Text: "$100 (+2%)"}},
	}
	got := renderMorningBrief(content, "", &events.Event{Zone: "UTC"}, time.Now(), "", false)
	overview := strings.SplitN(strings.SplitN(got, "## Brief\n\n", 2)[1], "\n", 2)[0]
	if overview != "Rail service resumes. Another story. Extra context." || len([]rune(overview)) > morningOverviewLimit {
		t.Fatal(overview)
	}
	if strings.Contains(overview, "…") || strings.Contains(overview, "Unrelated") {
		t.Fatal("overview was clipped instead of replaced", overview)
	}

	content = BriefContent{Markets: []BriefItem{{Title: "BTC", Text: "$100 (+2%)"}}}
	if got := morningOverview(content, false); got != "BTC: $100 (+2%)." {
		t.Fatal(got)
	}
}
