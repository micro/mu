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
	"mu/home"
	"mu/inbox"
	"mu/internal/api"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/thread"
	"mu/service/mail"
	host402 "mu/x402"
)

func TestConversationSurfacesBrowser(t *testing.T) {
	chrome := os.Getenv("CHROME_PATH")
	if testing.Short() || chrome == "" {
		t.Skip("requires Chrome")
	}
	const owner = "conversation_ui_fixture"
	auth.SetAccountForTest(&auth.Account{ID: owner, Name: "Asim", Approved: true, Admin: true})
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
	// Full HTML from an external mailer must not become page-level HTML or
	// raw source, and its table must fit a small screen.
	htmlMail := thread.OpenAt(owner, "mail", "ui-html-mail", time.Now().Add(-4*time.Hour))
	thread.Name(owner, htmlMail.ID, "HTML security notification")
	htmlBody := mail.Rendered(&mail.Message{Body: `<!-- mailer --><!doctype html><html xmlns="http://www.w3.org/1999/xhtml"><head><style>body{display:none}</style></head><body><table width="1200"><tr><td><h2>Review your account</h2><p><a href="https://example.test/security">Review activity</a></p></td><td><img src="https://tracker.invalid/pixel" alt="Logo"><script>window.badMail=true</script></td></tr></table></body></html>`})
	thread.Add(thread.Message{Account: owner, Thread: htmlMail.ID, From: "security@example.test", Role: thread.RolePerson, Text: "Review your account", Ref: "ui-html-mail-ref", Source: &thread.Source{Service: "mail", ID: "ui-html-mail-source"}, SourceHTML: htmlBody})
	briefMail := thread.Open(owner, "mail", "ui-brief-mail")
	thread.Name(owner, briefMail.ID, "Morning brief")
	briefText := "Good morning.\n\nIt’s Monday.\n\n## Brief\n\nRail services have resumed after repairs.\n\n## Upcoming\n\n- Breakfast\n\n## Headlines\n\n### Rail services resume\n\nRepairs finished overnight."
	thread.Add(thread.Message{Account: owner, Thread: briefMail.ID, From: "agent@" + mail.ConfiguredDomain(), To: owner + "+brief@" + mail.ConfiguredDomain(), Role: thread.RolePerson, Text: briefText, Source: &thread.Source{Service: "mail", ID: "ui-brief-source"}, SourceHTML: app.RenderString(briefText)})
	thread.Join(owner, briefMail.ID, thread.Party{Kind: thread.RolePerson, Key: "agent@" + mail.ConfiguredDomain(), Name: "Micro"})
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
		case "/home":
			home.Handler(w, r)
		case "/inbox":
			inbox.Handler(w, r)
		case "/agent", "/agent/micro":
			agent.ConsoleHandler(w, r)
		default:
			app.Serve().ServeHTTP(w, r)
		}
	}))
	defer srv.Close()
	alloc, stop := chromedp.NewExecAllocator(context.Background(), append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(chrome), chromedp.Flag("hide-scrollbars", false), chromedp.Flag("no-sandbox", true))...)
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
		if err := chromedp.Run(ctx, chromedp.Navigate(srv.URL+"/inbox?id="+htmlMail.ID), chromedp.WaitVisible(".ib-body h2", chromedp.ByQuery)); err != nil {
			t.Fatal(err)
		}
		capture(fmt.Sprintf("inbox-html-%d", width))
		var aligned []float64
		if err := chromedp.Run(ctx, chromedp.Evaluate(`(()=>{
 const menu=document.querySelector(".ib-toolbar details");menu.open=true;
 const starts=[...menu.querySelectorAll("form button")].map(button=>{
 const range=document.createRange();range.selectNodeContents(button);return range.getBoundingClientRect().left
 });
 menu.open=false;
 return starts;
 })()`, &aligned)); err != nil || len(aligned) != 3 || aligned[0] != aligned[1] || aligned[0] != aligned[2] {
			t.Fatalf("Inbox action labels at %dpx: %v %v", width, aligned, err)
		}
		var readable bool
		if err := chromedp.Run(ctx, chromedp.Evaluate(`(()=>{const body=document.querySelector('.ib-body');return body.innerText.includes('Review your account')&&!!body.querySelector('a[href="https://example.test/security"]')&&!body.innerText.includes('xmlns')&&!body.querySelector('script,style,img[src*=tracker]')&&!window.badMail&&document.documentElement.scrollWidth<=innerWidth+1})()`, &readable)); err != nil {
			t.Fatal(err)
		}
		if !readable {
			t.Fatalf("width %d: HTML email not safely readable or overflows page", width)
		}
		if err := chromedp.Run(ctx, chromedp.Navigate(srv.URL+"/inbox?id="+briefMail.ID), chromedp.WaitVisible(".morning-brief", chromedp.ByQuery)); err != nil {
			t.Fatal(err)
		}
		capture(fmt.Sprintf("inbox-brief-%d", width))
		var compact bool
		if err := chromedp.Run(ctx, chromedp.Evaluate(`(()=>{const bar=document.querySelector('.ib-toolbar'),mail=document.querySelector('.ib-mail-byline'),article=document.querySelector('.morning-brief'),h2=article.querySelector('h2'),h3=article.querySelector('h3'),items=bar.querySelector('.ib-toolbar-actions');return mail.querySelectorAll('time').length===1&&!mail.querySelector('details').open&&!document.querySelector('.ib-started')&&parseFloat(getComputedStyle(h2).fontSize)>parseFloat(getComputedStyle(h3).fontSize)&&Math.abs(bar.getBoundingClientRect().height-items.getBoundingClientRect().height)<4&&document.documentElement.scrollWidth<=innerWidth+1})()`, &compact)); err != nil || !compact {
			t.Fatalf("width %d: brief hierarchy or inbox metadata/toolbar regressed: %v", width, err)
		}
		if err := chromedp.Run(ctx, chromedp.Evaluate(`(()=>{const d=document.querySelector('.ib-address-details'),s=d.querySelector('summary');return s.textContent==='to Asim'&&document.querySelector('.ib-who-l').textContent==='Micro'&&!d.open&&getComputedStyle(s,'::before').transform!=='none'})()`, &compact)); err != nil || !compact {
			t.Fatalf("width %d: collapsed address details: %v", width, err)
		}
		if err := chromedp.Run(ctx, chromedp.Click(".ib-address-details summary", chromedp.ByQuery), chromedp.Evaluate(`(()=>{const d=document.querySelector('.ib-address-details');return d.open&&d.innerText.includes('agent@')&&d.innerText.includes('+brief@')&&getComputedStyle(d.querySelector('summary'),'::before').transform!=='none'})()`, &compact)); err != nil || !compact {
			t.Fatalf("width %d: expanded address details: %v", width, err)
		}
		capture(fmt.Sprintf("inbox-brief-addresses-%d", width))
		if err := chromedp.Run(ctx, chromedp.Navigate(srv.URL+"/inbox?id="+chat.ID), chromedp.WaitVisible(".assistant-transcript", chromedp.ByQuery), chromedp.Evaluate(`document.querySelectorAll('.ib-pager a').length>0 && [...document.querySelectorAll('.ib-pager a')].every(a=>a.pathname==='/inbox') && [...document.querySelectorAll('.ib-reply a')].some(a=>a.textContent==='Open chat') && location.pathname==='/inbox' && !document.querySelector('.ib-compose')`, &compact)); err != nil || !compact {
			t.Fatalf("width %d: assistant preview must keep Inbox controls: %v", width, err)
		}
		if err := chromedp.Run(ctx, chromedp.Navigate(srv.URL+"/agent/micro?session="+chat.ID), chromedp.WaitVisible(".assistant-toolbar", chromedp.ByQuery)); err != nil {
			t.Fatal(err)
		}
		const measure = `JSON.stringify([...document.querySelectorAll('body>.page>header,.ask-trigger,header .brand,header .account-menu')].map(el=>{const r=el.getBoundingClientRect();return [r.x,r.y,r.width,r.height]}))`
		var chatHeader, homeHeader string
		if err := chromedp.Run(ctx, chromedp.Evaluate(measure, &chatHeader), chromedp.Navigate(srv.URL+"/home"), chromedp.WaitVisible("header .brand", chromedp.ByQuery), chromedp.Evaluate("document.querySelector('main').style.minHeight='150vh';"+measure, &homeHeader), chromedp.Navigate(srv.URL+"/agent/micro?session="+chat.ID), chromedp.WaitVisible(".assistant-toolbar", chromedp.ByQuery)); err != nil {
			t.Fatal(err)
		}
		var askPlaced bool
		if err := chromedp.Run(ctx, chromedp.Evaluate(`document.querySelectorAll(".ask-trigger").length===1 && !!document.querySelector(".runtime-navigation>.ask-trigger:first-child + a[href='/home']")`, &askPlaced)); err != nil || !askPlaced {
			t.Fatalf("Ask Micro placement at %dpx: %v", width, err)
		}
		if chatHeader != homeHeader {
			t.Errorf("header shifted at %d: chat %s home %s", width, chatHeader, homeHeader)
		}
		if err := chromedp.Run(ctx, chromedp.Evaluate(`(()=>{
			const bottom = document.querySelector('body>.page>header').getBoundingClientRect().bottom;
			const bar = document.querySelector('main .assistant-toolbar');
			return !bar.textContent.includes('Open in Android') && ['.assistant-name', '.action-menu summary'].every(selector=>{
				const gap = bar.querySelector(selector).getBoundingClientRect().top - bottom;
				return gap >= 0 && gap <= 20;
			});
		})()`, &compact)); err != nil || !compact {
			t.Errorf("width %d: expected compact agent toolbar without Android link: %v", width, err)
		}
		capture(fmt.Sprintf("chat-closed-%d", width))
		if err := chromedp.Run(ctx,
			chromedp.Click(".ask-trigger", chromedp.ByQuery),
			chromedp.WaitVisible("#micro-chat[open]", chromedp.ByQuery),
			chromedp.Evaluate(`(()=>{
				const button = document.querySelector('.ask-trigger[aria-expanded=true]');
				const rect = button.getBoundingClientRect();
				const icon = button.querySelector('svg');
				const avatar = document.querySelector('header .account-avatar').getBoundingClientRect();
				const circle = icon.getBoundingClientRect();
				return rect.width >= 44 && rect.height >= 44 &&
					circle.width === avatar.width && circle.height === avatar.height &&
					getComputedStyle(icon).borderRadius === '50%' &&
					getComputedStyle(button).backgroundColor === 'rgba(0, 0, 0, 0)';
			})()`, &compact),
			chromedp.Click("[data-ask-close]", chromedp.ByQuery),
			chromedp.WaitNotVisible("#micro-chat", chromedp.ByQuery),
		); err != nil || !compact {
			t.Fatalf("width %d: expected avatar-sized Ask Micro circle inside a transparent 44px target: %v", width, err)
		}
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
