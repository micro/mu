package agent

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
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

func TestHomeRootBrowser(t *testing.T) {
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
		case "/home":
			active := th
			if id := r.URL.Query().Get("ask"); id != "" {
				active = HomeConversation(owner, id)
			}
			body := `<div class="home-launcher" data-home-workspace><section data-home-prompt>` + HomePrompt(owner, active, "") + `</section></div>`
			fmt.Fprint(w, app.ConsoleHTML("Home", body, &auth.Account{ID: owner}, r.URL.RequestURI()))
		default:
			fmt.Fprint(w, app.ConsoleHTML("Workspace", "<h1>Workspace</h1>", &auth.Account{ID: owner}, r.URL.RequestURI()))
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
	other := thread.Open(owner, thread.WebClient, "other")
	for _, width := range []int64{390, 1440} {
		if err := chromedp.Run(ctx,
			emulation.SetDeviceMetricsOverride(width, 900, 1, width < 600),
			chromedp.Navigate(server.URL+"/apps"),
			chromedp.Click(".ask-trigger", chromedp.ByQuery),
			chromedp.WaitVisible("#command-input", chromedp.ByQuery),
			chromedp.Evaluate(`document.querySelector('#command-form').dataset.thread`, &ownerThread),
			chromedp.Poll(`document.querySelector('#responses').scrollTop>0`, &ok),
			chromedp.Evaluate(`(()=>{const i=document.querySelector('#command-input');i.value='unsent draft';i.dispatchEvent(new Event('input'))})()`, nil),
			chromedp.Navigate(server.URL+"/home?ask="+other.ID),
			chromedp.Poll(`document.querySelector('#command-input').value===''`, &ok),
			chromedp.Navigate(server.URL+"/home"),
			chromedp.Poll(`document.querySelector('#command-input').value==='unsent draft'`, &ok),
		); err != nil || ownerThread != th.ID {
			t.Fatalf("Home thread or draft lost at %dpx: %v", width, err)
		}
	}
	if err := chromedp.Run(ctx,
		chromedp.Evaluate(`document.querySelector('#command-form').addEventListener('message-accepted',()=>window.accepted=true,{once:true})`, nil),
		chromedp.Click("#send", chromedp.ByQuery),
		chromedp.Poll(`window.accepted===true`, &ok),
		chromedp.Navigate(server.URL+"/work"),
	); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Second)
	before := polls.Load()
	time.Sleep(4 * time.Second)
	if polls.Load() != before {
		t.Fatal("polling continued away from Home")
	}
	if err := chromedp.Run(ctx,
		chromedp.Click(".ask-trigger", chromedp.ByQuery),
		chromedp.Poll(`document.querySelector('#responses').textContent.includes('unsent draft') && document.querySelector('#send').disabled`, &ok),
	); err != nil || !Pending(owner, th.ID) {
		t.Fatalf("queued work lost: %v", err)
	}
}
