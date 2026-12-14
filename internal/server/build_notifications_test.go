package server

import (
	"strings"
	"testing"

	"mu/internal/auth"
	"mu/internal/event"
	"mu/internal/push"
	"mu/internal/thread"
)

func TestBuildNotificationReplay(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("MU_DOMAIN", "studio.example.org")
	const owner = "studio-notification-test"
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true})
	defer auth.RemoveAccountForTest(owner)
	for _, state := range []string{"complete", "failed"} {
		e := event.Record{ID: "build-test-" + state, Account: owner, Resource: "job-" + state, Data: map[string]interface{}{"state": state}}
		count := 0
		send := func(account string, n push.Notification) {
			count++
			if account != owner || n.URL != "/apps/builds/"+e.Resource || strings.Contains(n.Title, "failed") != (state == "failed") {
				t.Fatalf("incorrect notification: %+v", n)
			}
		}
		for i := 0; i < 2; i++ {
			if err := deliverBuildNotification(e, send); err != nil {
				t.Fatal(err)
			}
		}
		th := thread.Open(owner, "studio", "studio-build:"+e.Resource)
		if count != 1 || th == nil || th.Subject == "" {
			t.Fatalf("missing inbox record or duplicate device notification: %d", count)
		}
		messages := thread.Messages(owner, th.ID, 2)
		if len(messages) != 1 || !strings.Contains(messages[0].Text, "(https://studio.example.org/apps/builds/"+e.Resource+")") {
			t.Fatalf("expected one absolute link for %s", state)
		}
	}
}
