package server

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"
	"unicode"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/event"
	"mu/internal/origin"
	"mu/internal/persist"
	"mu/internal/push"
	"mu/internal/result"
	"mu/internal/service"
	"mu/internal/thread"
	"mu/service/apps"
)

func watchBuildNotifications() {
	go func() {
		for {
			err := event.Consume(context.Background(), "studio-build-notifications", []string{"apps.build.finished"}, func(e event.Record) error {
				return deliverBuildNotification(e, push.Send)
			})
			app.Log("studio", "build notification consumer stopped: %v", err)
			time.Sleep(5 * time.Second)
		}
	}()
}

func deliverBuildNotification(e event.Record, send func(string, push.Notification)) error {
	return deliverBuildStatus(e, send, (apps.Server{}).BuildStatus)
}

func deliverBuildStatus(e event.Record, send func(string, push.Notification), lookup func(context.Context, *apps.BuildStatusRequest, *apps.BuildStatusResponse) error) error {
	if e.Account == "" || e.Resource == "" {
		return nil
	}
	if acc, err := auth.GetAccount(e.Account); err != nil || acc == nil {
		return nil
	}
	// Do not disclose a private prompt or provider error on a lock screen.
	link := "/apps/builds/" + url.PathEscape(e.Resource)
	ref := "studio-build:" + e.Resource
	label := "View in Studio"
	n := push.Notification{Tag: ref, From: "studio"}
	var items []result.Item
	details := ""
	switch e.Data["state"] {
	case "complete":
		n.Title, n.Body = "Your app is ready", "Open your new app."
		var status apps.BuildStatusResponse
		ctx := service.WithAccount(context.Background(), e.Account)
		if err := lookup(ctx, &apps.BuildStatusRequest{ID: e.Resource}, &status); err == nil && status.State == "complete" && status.URL != "" {
			link, label = status.URL, "Open app"
			if status.Item != nil {
				items = []result.Item{*status.Item}
				n.Title = buildReadyTitle(status.Item.Title)
			}
			n.Body = "Open your app in Micro."
			if elapsed := status.Updated.Sub(status.Created); !status.Created.IsZero() && elapsed >= time.Second {
				details = " Built in " + elapsed.Round(time.Second).String() + "."
			}
			details += " [Build details](" + origin.Self() + "/apps/builds/" + url.PathEscape(e.Resource) + ")"
		}
	case "failed":
		n.Title, n.Body = "App build failed", "Review the build and edit your request."
	default:
		return nil
	}
	key := "work/notifications/" + e.ID + ".json"
	if _, err := persist.Read(key); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	th := thread.Open(e.Account, "studio", ref)
	if th == nil {
		return fmt.Errorf("could not open Studio notification")
	}
	thread.Name(e.Account, th.ID, n.Title)
	// Push navigates inside the client. The thread is also served as email.
	n.URL = link
	body := "Your app is ready."
	if e.Data["state"] == "failed" {
		body = "App build failed."
	}
	body += " [" + label + "](" + origin.Self() + link + ")" + details
	if thread.Add(thread.Message{Account: e.Account, Thread: th.ID, Role: thread.RoleAgent, Text: body, Results: items, Ref: ref}) == "" {
		return fmt.Errorf("could not record Studio notification")
	}
	if err := thread.Flush(); err != nil {
		return err
	}
	// Reserve the external attempt before sending, as for schedule reminders.
	if err := persist.Write(key, []byte(`"attempted"`)); err != nil {
		return err
	}
	send(e.Account, n)
	return nil
}

// Keep model-supplied titles out of Markdown and raw prompts off the lock screen.
func buildReadyTitle(name string) string {
	name = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return ' '
		}
		return r
	}, name)), " ")
	if name == "" {
		return "Your app is ready"
	}
	if r := []rune(name); len(r) > 60 {
		name = string(r[:59]) + "…"
	}
	return name + " is ready"
}
