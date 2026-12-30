package server

import (
	"context"
	"mu/internal/app"
	"mu/internal/result"
	"mu/internal/service"
	"mu/service/apps"
	"strings"
	"testing"
	"time"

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

func TestBuildReadyTitle(t *testing.T) {
	if got := buildReadyTitle(" Expense\r\n Tracker "); got != "Expense Tracker is ready" {
		t.Fatal(got)
	}
	if got := buildReadyTitle(""); got != "Your app is ready" {
		t.Fatal(got)
	}
}

func TestBuildNotificationPreview(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "build-preview-owner"
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true})
	defer auth.RemoveAccountForTest(owner)
	e := event.Record{Account: owner, Resource: "preview-job", ID: "build-preview-fixture", Data: map[string]any{"state": "complete"}}
	var sent push.Notification
	err := deliverBuildStatus(e, func(_ string, n push.Notification) { sent = n }, func(ctx context.Context, q *apps.BuildStatusRequest, out *apps.BuildStatusResponse) error {
		if service.AccountFrom(ctx) != owner || q.ID != e.Resource {
			t.Fatal("wrong build")
		}
		*out = apps.BuildStatusResponse{State: "complete", Prompt: "private instructions", Created: time.Unix(100, 0), Updated: time.Unix(162, 0), URL: "/apps/build-preview-job", Item: &result.Item{Kind: "app", ID: "build-preview-job", Title: "Unit Price"}}
		return nil
	})
	if err != nil || sent.Title != "Unit Price is ready" || sent.URL != "/apps/build-preview-job" || strings.Contains(sent.Body, "private instructions") {
		t.Fatal(err, sent)
	}
	th := thread.Open(owner, "studio", "studio-build:"+e.Resource)
	messages := thread.Messages(owner, th.ID, 2)
	if len(messages) != 1 || !strings.Contains(messages[0].Text, "1m2s") || !strings.Contains(app.Results(messages[0].Results), "build-preview-job?widget=1") {
		t.Fatal(messages)
	}
}
