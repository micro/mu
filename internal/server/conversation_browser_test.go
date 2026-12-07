package server

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/chromedp"
	"mu/agent"
	"mu/inbox"
	"mu/internal/api"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/thread"
	host402 "mu/x402"
)

func TestConversationSurfacesBrowser(t *testing.T) {
	chrome := os.Getenv("CHROME_PATH")
	if testing.Short() || chrome == "" {
		t.Skip("requires Chrome")
	}
	const owner = "conversation_ui_fixture"
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true, Admin: true})
	defer auth.RemoveAccountForTest(owner)
	session, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	defer auth.EndSession(session.Token)
	for i, subject := range []string{"Your morning brief", "Train tickets for Saturday", "School trip confirmation"} {
		th := thread.OpenAt(owner, "mail", fmt.Sprintf("ui-mail-%d", i), time.Now().Add(-time.Duration(i+1)*time.Hour))
		thread.Name(owner, th.ID, subject)
		thread.Add(thread.Message{Account: owner, Thread: th.ID, From: "alex@example.test", Role: thread.RolePerson, Text: "Here are the details for your upcoming plans. Everything is ready for you to review."})
	}
	chat := thread.Open(owner, thread.WebClient, "ui-chat")
	thread.Name(owner, chat.ID, "Planning Saturday")
	thread.Add(thread.Message{Account: owner, Thread: chat.ID, Role: thread.RolePerson, Text: "Help me plan a day out by train."})
	thread.Add(thread.Message{Account: owner, Thread: chat.ID, Role: thread.RoleAgent, Text: "Which town would you like to visit, and what time do you need to be home?"})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
		w, done := app.TimeRequest(w, r)
		defer done()
		switch r.URL.Path {
		case "/session":
			host402.SessionHandler(w, api.CredentialRequest(r))
		case "/inbox":
			inbox.Handler(w, r)
		case "/agent", "/agent/micro":
			agent.ConsoleHandler(w, r)
		default:
			app.Serve().ServeHTTP(w, r)
		}
	}))
	defer srv.Close()
	alloc, stop := chromedp.NewExecAllocator(context.Background(), append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(chrome), chromedp.Flag("no-sandbox", true))...)
	defer stop()
	ctx, closeBrowser := chromedp.NewContext(alloc)
	defer closeBrowser()
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	capture := func(name string) {
		if dir := os.Getenv("UI_SCREENSHOTS"); dir != "" {
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			var image []byte
			if err := chromedp.Run(ctx, chromedp.CaptureScreenshot(&image)); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, name+".png"), image, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, width := range []int64{320, 390, 1440} {
		if err := chromedp.Run(ctx, emulation.SetDeviceMetricsOverride(width, 900, 1, width < 600), chromedp.Navigate(srv.URL+"/inbox"), chromedp.WaitVisible(".conversation-row", chromedp.ByQuery)); err != nil {
			t.Fatal(err)
		}
		capture(fmt.Sprintf("inbox-%d", width))
		var layout struct {
			Gap      float64
			Forms    bool
			Overflow bool
		}
		if err := chromedp.Run(ctx, chromedp.Evaluate(`(()=>{const rows=[...document.querySelectorAll('[data-inbox-list] .conversation-row')];return {Gap:rows[1].getBoundingClientRect().top-rows[0].getBoundingClientRect().bottom,Forms:[...document.querySelectorAll('.selectable-row input[type=checkbox]')].every(e=>e.form?.classList.contains('bulk-read')),Overflow:document.documentElement.scrollWidth>innerWidth+1}})()`, &layout)); err != nil {
			t.Fatal(err)
		}
		if layout.Gap < 12 || !layout.Forms || layout.Overflow {
			t.Fatalf("width %d inbox layout: %+v", width, layout)
		}
		if err := chromedp.Run(ctx, chromedp.Navigate(srv.URL+"/agent/micro?session="+chat.ID), chromedp.WaitVisible(".assistant-toolbar", chromedp.ByQuery)); err != nil {
			t.Fatal(err)
		}
		capture(fmt.Sprintf("chat-closed-%d", width))
		var hidden bool
		if err := chromedp.Run(ctx, chromedp.Evaluate(`document.querySelector('[data-save-conversation] button').getClientRects().length===0`, &hidden)); err != nil {
			t.Fatal(err)
		}
		if !hidden {
			t.Fatal("Closed menu leaks its bookmark button")
		}

		if err := chromedp.Run(ctx, chromedp.Click(".assistant-toolbar summary", chromedp.ByQuery), chromedp.WaitVisible("[data-save-conversation] button", chromedp.ByQuery)); err != nil {
			t.Fatal(err)
		}
		capture(fmt.Sprintf("chat-menu-%d", width))
		var valid bool
		if err := chromedp.Run(ctx, chromedp.Evaluate(`(()=>{const button=document.querySelector('[data-save-conversation] button');const menu=button.closest('.action-menu-items');const r=menu.getBoundingClientRect();return button.textContent==='Add to Saved'&&getComputedStyle(button).boxShadow==='none'&&r.left>=0&&r.right<=innerWidth&&menu.textContent.includes('Chats are kept automatically.')})()`, &valid)); err != nil {
			t.Fatal(err)
		}
		if !valid {
			t.Fatalf("width %d: invalid menu styling or explanation", width)
		}
		if err := chromedp.Run(ctx, chromedp.Evaluate(`document.dispatchEvent(new KeyboardEvent('keydown',{key:'Escape',bubbles:true}))`, nil), chromedp.Evaluate(`!document.querySelector('.assistant-toolbar details').open && document.activeElement.matches('.assistant-toolbar summary')`, &valid)); err != nil {
			t.Fatal(err)
		}
		if !valid {
			t.Fatal("Escape should close the menu and restore focus")
		}
		if err := chromedp.Run(ctx, chromedp.Click(".assistant-toolbar summary", chromedp.ByQuery), chromedp.Click(".assistant-name", chromedp.ByQuery), chromedp.Evaluate(`!document.querySelector('.assistant-toolbar details').open`, &valid)); err != nil {
			t.Fatal(err)
		}
		if !valid {
			t.Fatal("Click outside should dismiss menu")
		}

	}
	if err := chromedp.Run(ctx, chromedp.Click(".assistant-toolbar summary", chromedp.ByQuery), chromedp.Click("[data-save-conversation] button", chromedp.ByQuery), chromedp.WaitVisible(".assistant-toolbar", chromedp.ByQuery), chromedp.WaitReady(`[data-save-conversation] input[value="unsave"]`, chromedp.ByQuery)); err != nil {
		t.Fatal(err)
	}
	if !thread.Get(owner, chat.ID).Saved {
		t.Fatal("Bookmark form did not save conversation")
	}
	if err := chromedp.Run(ctx, chromedp.Navigate(srv.URL+"/inbox?filter=saved"), chromedp.WaitVisible(".conversation-row", chromedp.ByQuery)); err != nil {
		t.Fatal(err)
	}
	capture("inbox-saved")
	// Without unread messages the list has no bulk form and still needs gaps.
	for _, th := range thread.List(owner, 0) {
		thread.MarkSeen(owner, th.ID)
	}
	if err := chromedp.Run(ctx, chromedp.Navigate(srv.URL+"/inbox"), chromedp.WaitVisible(".conversation-row", chromedp.ByQuery)); err != nil {
		t.Fatal(err)
	}
	var spaced bool
	if err := chromedp.Run(ctx, chromedp.Evaluate(`(()=>{const rows=document.querySelectorAll('.conversation-list>.conversation-row');return rows.length>=2&&rows[1].getBoundingClientRect().top-rows[0].getBoundingClientRect().bottom>=12})()`, &spaced)); err != nil {
		t.Fatal(err)
	}
	if !spaced {
		t.Fatal("Read conversations need spacing too")
	}
	if err := chromedp.Run(ctx, chromedp.Navigate(srv.URL+"/inbox?filter=unread"), chromedp.WaitVisible(".conversation-list", chromedp.ByQuery)); err != nil {
		t.Fatal(err)
	}
	capture("inbox-empty")

}
