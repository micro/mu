package agent

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/chromedp"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/thread"
)

func TestRootPanelBrowser(t *testing.T) {
	chrome := os.Getenv("CHROME_PATH")
	if testing.Short() || chrome == "" {
		t.Skip("requires Chrome")
	}
	t.Setenv("HOME", t.TempDir())
	const owner = "root_browser_owner"
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true, Admin: true})
	defer auth.RemoveAccountForTest(owner)
	session, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	defer auth.EndSession(session.Token)
	oldReady := app.AgentReady
	app.AgentReady = func() bool { return true }
	defer func() { app.AgentReady = oldReady }()
	replies.once.Do(func() {})
	replies.jobs = map[string]pendingReply{}
	replies.active = map[string]string{}
	th := thread.Root(owner)
	for i := 0; i < 30; i++ {
		role := thread.RolePerson
		if i%2 == 1 {
			role = thread.RoleAgent
		}
		thread.Add(thread.Message{Account: owner, Thread: th.ID, Role: role, Text: fmt.Sprintf("Message %d %s", i, strings.Repeat("content ", 20))})
	}
	var polls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
		switch r.URL.Path {
		case "/agent":
			Handler(w, r)
		case "/agent/pending":
			polls.Add(1)
			PendingHandler(w, r)
		case "/mu.css", "/mu.js":
			app.Serve().ServeHTTP(w, r)
		default:
			fmt.Fprint(w, app.ConsoleHTML("Workspace", `<h1>Workspace</h1><button data-ask-open>Ask Micro</button>`, &auth.Account{ID: owner}, r.URL.RequestURI()))
		}
	}))
	defer server.Close()
	alloc, stop := chromedp.NewExecAllocator(context.Background(), append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(chrome), chromedp.Flag("no-sandbox", true))...)
	defer stop()
	ctx, cancel := chromedp.NewContext(alloc)
	defer cancel()
	ctx, timeout := context.WithTimeout(ctx, 90*time.Second)
	defer timeout()
	var ok bool
	var ownerThread string
	frameReady := `document.querySelector('[data-ask-frame]').contentDocument?.querySelector('#command-form')?.dataset.scrollReady==='true'`
	for _, width := range []int64{390, 1440} {
		if err := chromedp.Run(ctx,
			emulation.SetDeviceMetricsOverride(width, 800, 1, width < 700),
			chromedp.Navigate(server.URL+"/home"),
			chromedp.Evaluate(`sessionStorage.clear()`, nil),
			chromedp.Click("main [data-ask-open]", chromedp.ByQuery),
			chromedp.Poll(frameReady, &ok),
			chromedp.Evaluate(`(()=>{const log=document.querySelector("[data-ask-frame]").contentDocument.querySelector("#responses");if(log.scrollHeight-log.clientHeight-log.scrollTop>2)return false;const p=document.querySelector('[data-ask-panel]').getBoundingClientRect();return p.left>=0&&p.right<=innerWidth&&p.top>=0&&p.bottom<=innerHeight})()`, &ok),
		); err != nil || !ok {
			t.Fatalf("panel layout %d: %v", width, err)
		}
		if dir := os.Getenv("UI_SCREENSHOTS"); dir != "" {
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			var image []byte
			if err := chromedp.Run(ctx, chromedp.CaptureScreenshot(&image)); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("root-%d.png", width)), image, 0600); err != nil {
				t.Fatal(err)
			}
		}
		if err := chromedp.Run(ctx,
			chromedp.Evaluate(`(()=>{const d=document.querySelector('[data-ask-frame]').contentDocument,i=d.querySelector('#command-input'),log=d.querySelector('#responses');i.value='unsent draft';i.dispatchEvent(new Event('input',{bubbles:true}));log.scrollTop=100;})()`, nil),
			chromedp.Click("[data-ask-close]", chromedp.ByQuery),
			chromedp.Click(".ask-trigger", chromedp.ByQuery),
			chromedp.Evaluate(`(()=>{const d=document.querySelector('[data-ask-frame]').contentDocument;return d.querySelector('#command-input').value==='unsent draft'&&d.querySelector('#responses').scrollTop===100})()`, &ok),
		); err != nil || !ok {
			t.Fatalf("dismissal lost state at %d: %v", width, err)
		}
		if err := chromedp.Run(ctx,
			chromedp.Navigate(server.URL+"/apps"),
			chromedp.Click(".ask-trigger", chromedp.ByQuery),
			chromedp.Poll(frameReady, &ok),
			chromedp.Evaluate(`document.querySelector("[data-ask-frame]").contentDocument.querySelector("#responses").scrollTop===100&&document.querySelector("[data-ask-frame]").contentDocument.querySelector("#command-input").value==="unsent draft"`, &ok),
		); err != nil || !ok {
			t.Fatalf("navigation lost state at %d: %v", width, err)
		}
		if err := chromedp.Run(ctx, chromedp.Click("[data-ask-close]", chromedp.ByQuery)); err != nil {
			t.Fatal(err)
		}
	}
	if err := chromedp.Run(ctx,
		chromedp.Navigate(server.URL+"/studio"),
		chromedp.Click(".ask-trigger", chromedp.ByQuery),
		chromedp.Poll(frameReady, &ok),
		chromedp.Evaluate(`(()=>{const d=document.querySelector('[data-ask-frame]').contentDocument,i=d.querySelector('#command-input');i.value='queued question';i.dispatchEvent(new Event('input',{bubbles:true}));d.querySelector('#command-form').addEventListener('message-accepted',()=>window.accepted=true,{once:true});d.querySelector('#command-form').requestSubmit()})()`, nil),
		chromedp.Poll(`window.accepted===true`, &ok),
	); err != nil {
		var details string
		_ = chromedp.Run(ctx, chromedp.Evaluate(`(()=>{const d=document.querySelector('[data-ask-frame]').contentDocument;return d.querySelector('#status').textContent+' / '+d.querySelector('#responses').textContent.slice(-500)})()`, &details))
		t.Fatalf("%v: %s", err, details)
	}
	if err := chromedp.Run(ctx,
		chromedp.Navigate(server.URL+"/work"),
		chromedp.Click(".ask-trigger", chromedp.ByQuery),
		chromedp.Poll(frameReady, &ok),
		chromedp.Poll(`(()=>{const d=document.querySelector('[data-ask-frame]').contentDocument;return d.querySelector('#responses').textContent.includes('queued question')&&!d.querySelector('#send').disabled})()`, &ok),
	); err != nil {
		t.Fatalf("navigation interrupted queued response: %v", err)
	}
	if err := chromedp.Run(ctx, chromedp.Click("[data-ask-close]", chromedp.ByQuery)); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Second)
	before := polls.Load()
	time.Sleep(4 * time.Second)
	if polls.Load() != before {
		t.Fatal("dismissed panel continued polling")
	}
	if err := chromedp.Run(ctx,
		chromedp.Navigate(server.URL+"/apps"),
		chromedp.Click(".ask-trigger", chromedp.ByQuery),
		chromedp.Poll(frameReady, &ok),
		chromedp.Evaluate(`document.querySelector('[data-ask-frame]').contentDocument.querySelector('#command-form').dataset.thread`, &ownerThread),
	); err != nil {
		t.Fatal(err)
	}
	replies.Lock()
	var room string
	for _, job := range replies.jobs {
		if job.Thread == th.ID {
			room = job.Context.Room
		}
	}
	replies.Unlock()
	if room != "studio" {
		t.Fatalf("expected Studio request context, got %q", room)
	}
	if ownerThread != th.ID || !Pending(owner, th.ID) {
		t.Fatal("queued work or root identity was lost")
	}
}
