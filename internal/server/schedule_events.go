package server

import (
	"context"
	"fmt"
	"html"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/event"
	"mu/internal/group"
	"mu/internal/origin"
	"mu/internal/persist"
	"mu/internal/push"
	"mu/internal/service"
	"mu/internal/thread"
	"mu/service/chat"
	"mu/service/events"
	"mu/service/mail"
	"net/url"
	"os"
	"strings"
	"time"
)

func inviteSchedule(e *events.Event) {

	domain := mail.ConfiguredDomain()
	if domain == "" || domain == "localhost" {
		return
	}
	acc, err := auth.GetAccount(e.Owner)
	if err != nil || acc.Email == "" || !acc.EmailVerified {
		return
	}
	when := e.LocalTime().Format("Mon 2 Jan 2006, 15:04 MST")
	heading, subject := "Scheduled with Micro:", "Event: "
	if e.Sequence > 0 {
		heading, subject = "Schedule updated — this replaces the previous time:", "Updated event: "
	}
	body := fmt.Sprintf(`<p>%s</p><p class="status-icon"><strong>%s</strong><br>%s</p>`,
		heading, html.EscapeString(e.Title), html.EscapeString(when))
	if e.Note != "" {
		body += `<p>` + html.EscapeString(e.Note) + `</p>`
	}
	if e.Prompt != "" {
		body += `<p>At this time, Micro will attempt the following instruction and send the outcome to your inbox:</p><p>` + html.EscapeString(e.Prompt) + `</p>`
	} else {
		body += `<p>At this time, Micro will send a reminder to your subscribed devices. This does not schedule agent work.</p>`
	}
	if e.Repeat != "" {
		body += `<p>Repeats: ` + html.EscapeString(e.Repeat) + `</p>`
	}
	body += `<p><a href="` + html.EscapeString(strings.TrimRight(origin.Self(), "/")+"/events?id="+e.ID) + `">View schedule</a></p>`
	body += `<p class="text-muted text-sm">You can add a copy to your calendar using the attached invite. Changes in that calendar do not change Micro's schedule.</p>`
	ics := events.ICS(e, acc.Email)
	if _, err := mail.SendCalendarInvite("Micro", "no-reply@"+domain, acc.Email, subject+e.Title, body, ics); err != nil {
		app.Log("events", "calendar invite to %s failed: %v", acc.Email, err)
	}

}

func watchScheduleEvents() {
	go func() {
		for {
			err := event.Consume(context.Background(), "schedule-notifications", []string{event.ScheduleDue, event.ScheduleAdvance, "events.changed"}, func(e event.Record) error {
				// External delivery cannot be rolled back. Reserve it before
				// sending so a crash/replay cannot send the same invite twice.
				key := "work/notifications/" + e.ID + ".json"
				if _, err := persist.Read(key); err == nil {
					return nil
				} else if !os.IsNotExist(err) {
					return err
				}
				if e.Type == event.ScheduleAdvance {
					when := time.Time{}
					switch v := e.Data["when"].(type) {
					case time.Time:
						when = v
					case string:
						when, _ = time.Parse(time.RFC3339Nano, v)
					}
					if when.IsZero() || !when.After(time.Now()) {
						return nil
					}
					if e.Data["recipient"] != "user" {
						return nil
					}
					current := false
					for _, s := range events.List(e.Account) {
						if s.ID == e.Resource && !s.Paused && fmt.Sprint(s.Sequence) == e.Version {
							current = true
						}
					}
					if !current {
						return nil
					}
					title, _ := e.Data["title"].(string)
					note, _ := e.Data["note"].(string)
					link := "/events?id=" + url.QueryEscape(e.Resource)
					if !strings.HasPrefix(e.Account, "group:") {
						if err := recordCalendarReminder(e.Account, e.ID, "Upcoming: "+title, note, link); err != nil {
							return err
						}
					}
					if err := persist.Write(key, []byte(`"attempted"`)); err != nil {
						return err
					}
					push.Send(e.Account, push.Notification{Title: "Upcoming: " + title, Body: note, URL: link})
					return nil
				}
				if e.Type == event.ScheduleDue {
					if agentWork, _ := e.Data["agent_work"].(bool); agentWork {
						return nil
					}
					if kind, _ := e.Data["kind"].(string); kind != "" {
						return nil
					}
					title, _ := e.Data["title"].(string)
					note, _ := e.Data["note"].(string)
					g, shared := group.FromScope(e.Account)
					link := "/events?id=" + url.QueryEscape(e.Resource)
					if !strings.HasPrefix(e.Account, "group:") {
						if err := recordCalendarReminder(e.Account, e.ID, "Reminder: "+title, note, link); err != nil {
							return err
						}
					}
					if err := persist.Write(key, []byte(`"attempted"`)); err != nil {
						return err
					}
					if shared {
						_ = chat.DeliverGroup(group.RoomPrefix+g.ID, "micro", title+"\n\n"+note)
						for member := range g.Members {
							if g.Muted[member] {
								continue
							}
							push.Send(member, push.Notification{Title: title, Body: note, URL: "/groups?id=" + g.ID + "&view=events"})
						}
					} else {
						push.Send(e.Account, push.Notification{Title: "⏰ " + title, Body: note, URL: link})
					}
					return nil
				}
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				var rsp events.ReadResponse
				if err := service.Call(service.WithAccount(ctx, e.Account), "events", "Server.Read", &events.ReadRequest{ID: e.Resource}, &rsp); err != nil {
					return err
				}
				if rsp.Item != nil && fmt.Sprint(rsp.Item.Sequence) == e.Version {
					if err := persist.Write(key, []byte(`"attempted"`)); err != nil {
						return err
					}
					inviteSchedule(rsp.Item)
				}
				return nil
			})
			app.Log("events", "notification subscriber stopped: %v", err)
			time.Sleep(5 * time.Second)
		}
	}()
}

// A stable, account-scoped thread and message reference make replay idempotent.
func recordCalendarReminder(owner, ref, title, note, link string) error {
	th := thread.Open(owner, "calendar", "reminder:"+ref)
	if th == nil {
		return fmt.Errorf("could not open calendar reminder")
	}
	thread.Name(owner, th.ID, title)
	body := "[View events](" + link + ")"
	if note != "" {
		body = note + "\n\n" + body
	}
	if thread.Add(thread.Message{Account: owner, Thread: th.ID, Role: thread.RoleAgent, Text: body, Ref: ref}) == "" {
		return fmt.Errorf("could not record calendar reminder")
	}
	return thread.Flush()
}
