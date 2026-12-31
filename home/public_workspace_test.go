package home

import (
	"mu/agent/brief"
	"mu/internal/userdb"
	"mu/service/apps"
	"strings"
	"testing"
	"time"
)

func TestGuestBriefSources(t *testing.T) {
	s := publicSnapshot{Edition: brief.Entry{Text: "A < B", Material: "sensitive", Stories: []brief.Story{{Title: "News", Detail: "Details", Sources: []string{"javascript:alert(1)", "https://example.org/news"}}}}}
	body := briefCard("guest-today", s.Edition)
	if !strings.Contains(body, "A &lt; B") || !strings.Contains(body, "/brief?id="+s.Edition.ID()) || strings.Contains(body, "Details") || strings.Contains(body, "Read more") || strings.Contains(body, "javascript:") || strings.Contains(body, "sensitive") {
		t.Fatal(body)
	}
}
func TestGuestRequestScope(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, title := range []string{"public-idea", "private-idea"} {
		rec, err := userdb.Create(apps.StudioRequestsNamespace, "public-fixture", "posts", map[string]any{"title": title, "body": "unneeded-body"}, title == "public-idea")
		if err != nil {
			t.Fatal(err)
		}
		defer userdb.Delete(apps.StudioRequestsNamespace, "public-fixture", "posts", rec.ID)
	}
	if cards := publicHomeSnapshot("").cards(); !strings.Contains(cards, `id="guest-inbox"`) || !strings.Contains(cards, `>Inbox</a>`) {
		t.Fatal("missing guest Inbox heading")
	}
	for _, v := range []string{publicHomeSnapshot("").cards(), guestContext("")} {
		if !strings.Contains(v, "public-idea") || strings.Contains(v, "private-idea") || strings.Contains(v, "unneeded-body") {
			t.Fatal(v)
		}
	}
}

func TestGuestFeedWithoutEdition(t *testing.T) {
	s := publicSnapshot{Headlines: []publicItem{{Title: "Ta-Ha 20:78", URL: "/news?id=verse"}}}
	if got := briefCard("guest-today", s.Edition); got != "" {
		t.Fatal(got)
	}
}

func TestRecentUpdatesMixesSources(t *testing.T) {
	now := time.Now()
	rows := []publicItem{{"New", "News", "/1", now}, {"Newer", "News", "/2", now.Add(-time.Minute)}, {"More", "News", "/3", now.Add(-time.Hour)}, {"App", "App", "/4", now.Add(-2 * time.Hour)}, {"Post", "Post", "/5", now.Add(-3 * time.Hour)}}
	got := recentUpdates(rows, now)
	if len(got) != 3 || got[0].URL != "/1" || got[1].URL != "/4" || got[2].URL != "/5" {
		t.Fatal(got)
	}
	if got := recentUpdates(rows[:3], now); len(got) != 3 {
		t.Fatal(got)
	}
}
