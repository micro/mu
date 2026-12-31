package server

import (
	"mu/agent/brief"
	"mu/internal/userdb"
	"mu/service/apps"
	"strings"
	"testing"
)

func TestGuestBriefSources(t *testing.T) {
	s := publicSnapshot{Edition: brief.Entry{Text: "A < B", Material: "sensitive", Stories: []brief.Story{{Title: "News", Detail: "Details", Sources: []string{"javascript:alert(1)", "https://example.org/news"}}}}}
	body := s.today()
	if !strings.Contains(body, "A &lt; B") || !strings.Contains(body, "example.org/news") || strings.Contains(body, "javascript:") || strings.Contains(body, "sensitive") {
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

func TestGuestGreetingWithoutEdition(t *testing.T) {
	s := publicSnapshot{Headlines: []publicItem{{Title: "Ta-Ha 20:78", URL: "/news?id=verse"}}}
	if got := s.today(); !strings.Contains(got, "Hi, I’m Micro") || strings.Contains(got, "/news") {
		t.Fatal(got)
	}
}
