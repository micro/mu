package inbox

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"mu/internal/google"
	"mu/internal/thread"
)

func TestAllInboxInterleavesConnectedGmailReadOnly(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "unified-inbox-test"
	google.Store(owner, "example@example.test", "test-token", []string{google.GmailScope})
	defer google.Store(owner, "", "", nil)
	now := time.Now()
	for _, local := range []struct {
		subject string
		at      time.Time
	}{
		{"Newest local", now},
		{"Oldest local", now.Add(-2 * time.Hour)},
	} {
		th := thread.OpenAt(owner, "mail", local.subject, local.at)
		thread.Name(owner, th.ID, local.subject)
	}
	loader := func(_ context.Context, got string) (google.GmailPage, error) {
		if got != owner {
			t.Fatalf("Gmail loaded for %q", got)
		}
		return google.GmailPage{
			Messages: []google.GmailMessage{{ID: "message1", Subject: "<Gmail subject>", ReceivedAt: now.Add(-time.Hour)}},
			NextPage: "next-page",
		}, nil
	}
	render := func(target string, load func(context.Context, string) (google.GmailPage, error)) string {
		w := httptest.NewRecorder()
		priority(w, httptest.NewRequest(http.MethodGet, target, nil), owner, load)
		return w.Body.String()
	}
	body := render("/inbox", loader)
	newest := strings.Index(body, "Newest local")
	gmail := strings.Index(body, "&lt;Gmail subject&gt;")
	oldest := strings.Index(body, "Oldest local")
	if newest < 0 || gmail <= newest || oldest <= gmail {
		t.Fatal("local and Gmail messages should share date order")
	}
	if strings.Contains(body, `>Gmail</a>`) || !strings.Contains(body, `message=message1`) ||
		!strings.Contains(body, `folder=inbox&amp;page=next-page`) {
		t.Fatal("expected a Gmail message link and older Gmail access without a Gmail tab")
	}
	render("/inbox?filter=unread", func(context.Context, string) (google.GmailPage, error) {
		t.Fatal("Gmail cannot be marked read through the local Inbox")
		return google.GmailPage{}, nil
	})
}
