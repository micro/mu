package inbox

import (
	"context"
	"fmt"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/event"
	"mu/internal/persist"
	"mu/internal/service"
	"mu/internal/thread"
	"mu/service/mail"
	"os"
	"strings"
	"sync"
	"time"
)

// Load owns the incoming-message projection, independent of agent execution.
// The checkpoint follows Flush, so a restart cannot acknowledge an unsaved index.
func Load() {
	thread.Load()
	go func() {
		reconcileSources()
		repairMailHTML()
	}()
	go func() {
		for {
			err := event.Consume(context.Background(), "inbox", []string{"mail.received", event.ChatRecorded, "sms.created", "sms.updated", "sms.deleted", "mail.deleted"}, indexArrival)
			app.Log("inbox", "arrival consumer stopped: %v", err)
			time.Sleep(5 * time.Second)
		}
	}()
}

func indexArrival(e event.Record) error { return projectArrival(e, true) }

var projectionMu sync.Mutex

func projectArrival(e event.Record, flush bool) error {
	projectionMu.Lock()
	defer projectionMu.Unlock()
	if strings.HasSuffix(e.Type, ".deleted") {
		thread.InvalidateSource(e.Account, e.Service, e.Resource)
		return thread.Flush()
	}
	if e.Service == "sms" && e.Data["collection"] != "messages" {
		return nil
	}
	source := thread.Source{Service: e.Service, ID: e.Resource, Version: e.Version}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	m, err := readSource(ctx, e.Account, source)
	if err != nil {
		return err
	}
	return cacheArrival(e, m, flush)
}

func cacheArrival(e event.Record, m *service.SourceMessage, flush bool) error {
	source := thread.Source{Service: e.Service, ID: e.Resource, Version: e.Version}
	if m == nil {
		return nil // Deleted before indexing; do not block later arrivals.
	}
	if e.Service == "sms" && m.Direction != "in" {
		return nil
	}
	client := e.Service
	if m.Channel == "whatsapp" {
		client = thread.WhatsAppClient
	}
	ref := m.Ref
	if ref == "" {
		ref = e.Service + ":" + e.Resource
	}
	th := thread.ByRef(e.Account, ref)
	if th == nil {
		th = thread.OpenAt(e.Account, client, m.Conversation, m.At)
	}
	if th == nil {
		return fmt.Errorf("could not index arrival")
	}
	subject := m.Subject
	if subject == "" {
		subject = m.From
	}
	thread.Name(e.Account, th.ID, mailSubject(subject))
	text := m.Text
	if text == "" {
		text = "(message)"
	}
	from := m.From
	if m.Direction == "out" {
		from = ""
	}
	thread.Add(thread.Message{Account: e.Account, Thread: th.ID, Role: thread.RolePerson, Text: text, Ref: ref, From: from, To: m.To, At: m.At, Source: &source, SourceHTML: m.HTML})
	if e.Service == "mail" && from != "" {
		if name, ok := m.Facts["from_name"].(string); ok && strings.TrimSpace(name) != "" {
			thread.Join(e.Account, th.ID, thread.Party{Kind: thread.RolePerson, Key: from, Name: strings.TrimSpace(name)})
		}
	}
	if flush {
		return thread.Flush()
	}
	return nil
}

func readSource(ctx context.Context, account string, source thread.Source) (*service.SourceMessage, error) {
	var rsp service.SourceResponse
	err := service.Call(service.WithAccount(ctx, account), source.Service, service.RPC(source.Service, "Source"), &service.SourceRequest{ID: source.ID}, &rsp)
	return rsp.Item, err
}

// Rebuild the derived view for older installations once at startup. It runs in
// the background; rendering continues from the existing index during migration.
func reconcileSources() {
	const marker = "inbox/projection-v1.json"
	if _, err := persist.Read(marker); err == nil {
		return
	} else if !os.IsNotExist(err) {
		app.Log("inbox", "could not read migration state: %v", err)
		return
	}
	complete := true
	for _, account := range auth.AllAccounts() {
		for _, name := range []string{"mail", "chat", "sms"} {
			for offset := 0; ; {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				var rsp service.SourcesResponse
				err := service.Call(service.WithAccount(ctx, account.ID), name, service.RPC(name, "Sources"), &service.SourcesRequest{Offset: offset, Limit: 100}, &rsp)
				cancel()
				if err != nil {
					complete = false
					app.Log("inbox", "source reconciliation %s failed: %v", name, err)
					break
				}
				for _, id := range rsp.IDs {
					if err := projectArrival(event.Record{Service: name, Account: account.ID, Resource: id, Data: map[string]interface{}{"collection": "messages"}}, false); err != nil {
						complete = false
						app.Log("inbox", "source reconciliation failed: %v", err)
					}
				}
				if err := thread.Flush(); err != nil {
					complete = false
					app.Log("inbox", "could not save source index: %v", err)
					break
				}
				if rsp.Next <= offset {
					break
				}
				offset = rsp.Next
			}
		}
	}
	if complete {
		if err := persist.Write(marker, []byte(`true`)); err != nil {
			app.Log("inbox", "could not save migration state: %v", err)
		}
	}

}

// Repair only cached mail documents affected by the old HTML renderer. Keep
// source records, message IDs, user state and the original IMAP content intact.
func repairMailHTML() {
	const marker = "inbox/mail-html-v1.json"
	if _, err := persist.Read(marker); err == nil {
		return
	} else if !os.IsNotExist(err) {
		app.Log("inbox", "could not read mail repair state: %v", err)
		return
	}
	complete := true
	for _, account := range auth.AllAccounts() {
		if err := repairAccountMailHTML(account.ID); err != nil {
			app.Log("inbox", "could not repair cached mail: %v", err)
			complete = false
		}
	}
	if complete {
		if err := persist.Write(marker, []byte(`true`)); err != nil {
			app.Log("inbox", "could not save mail repair state: %v", err)
		}
	}
}

func repairAccountMailHTML(account string) error {
	var firstErr error
	for _, conversation := range thread.Export(account) {
		for _, m := range conversation.Messages {
			if m.Source == nil || m.Source.Service != "mail" || m.Source.ID == "" ||
				!(mail.NeedsHTMLRepair(m.SourceHTML) || mail.NeedsHTMLRepair(m.Text)) {
				continue
			}
			projectionMu.Lock()
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			item, err := readSource(ctx, account, *m.Source)
			cancel()
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
			} else if item != nil {
				text := item.Text
				if text == "" {
					text = "(message)"
				}
				thread.RefreshSourceBody(account, conversation.Thread.ID, m.ID, *m.Source, text, item.HTML)
			}
			projectionMu.Unlock()
		}
	}
	if err := thread.Flush(); err != nil {
		return err
	}
	return firstErr
}
