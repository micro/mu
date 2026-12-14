package server

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"time"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/event"
	"mu/internal/origin"
	"mu/internal/persist"
	"mu/internal/push"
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
	switch e.Data["state"] {
	case "complete":
		n.Title, n.Body = "Your app is ready", "Open your new app."
		var status apps.BuildStatusResponse
		ctx := service.WithAccount(context.Background(), e.Account)
		if err := (apps.Server{}).BuildStatus(ctx, &apps.BuildStatusRequest{ID: e.Resource}, &status); err == nil && status.State == "complete" && status.URL != "" {
			link, label = status.URL, "Open app"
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
	body := n.Title + ". [" + label + "](" + origin.Self() + link + ")"
	if thread.Add(thread.Message{Account: e.Account, Thread: th.ID, Role: thread.RoleAgent, Text: body, Ref: ref}) == "" {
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
