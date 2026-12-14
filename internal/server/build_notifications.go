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
	"mu/internal/persist"
	"mu/internal/push"
	"mu/internal/thread"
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
	n := push.Notification{URL: link, Tag: ref, From: "studio"}
	switch e.Data["state"] {
	case "complete":
		n.Title, n.Body = "Your app is ready", "Open your new app."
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
	body := n.Title + ". [View in Studio](" + link + ")"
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
