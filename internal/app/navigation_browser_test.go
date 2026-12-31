package app

import (
	"context"
	"fmt"
	"github.com/chromedp/cdproto/input"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
	"mu/internal/auth"
)

func TestResponsiveRuntimeNavigation(t *testing.T) {
	if testing.Short() {
		t.Skip("browser UI test runs separately from the short backend suite")
	}
	browser := os.Getenv("CHROME_PATH")
	if browser != "" {
		if _, err := os.Stat(browser); err != nil {
			t.Fatalf("configured Chrome: %v", err)
		}
	}
	for _, name := range []string{"google-chrome", "chromium", "chromium-browser"} {
		if browser != "" {
			break
		}
		if path, err := exec.LookPath(name); err == nil {
			browser = path
			break
		}
	}
	if browser == "" {
		t.Skip("Chrome unavailable")
	}
	css, err := os.ReadFile("html/mu.css")
	if err != nil {
		t.Fatal(err)
	}
	js, err := os.ReadFile("html/mu.js")
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/mu.css":
			w.Header().Set("Content-Type", "text/css")
			w.Write(css)
		case "/mu.js":
			w.Header().Set("Content-Type", "text/javascript")
			w.Write(js)
		default:
			w.Header().Set("Content-Type", "text/html")
			body := `<h1>Home</h1><div class="section-stack"><section class="record-card"><h2>Agents</h2><p>Micro</p><p>A personal assistant</p></section><section class="record-card"><h2>Inbox</h2><p>No unread messages.</p></section><section class="record-card"><h2>Scheduled</h2><p>Morning Brief</p></section></div>`
			title := "Home"
			links := []ViewLink{{Key: "kids", Label: "Kids", URL: "/home?view=kids"}}
			body += ViewNavigation("Home views", "overview", links, false)
			if r.URL.Path == "/home" && r.URL.Query().Get("view") == "kids" {
				title = "Kids"
				body = `<h1>Kids</h1><p>Play and learn.</p>` + ViewNavigation("Home views", "kids", links, false)
			}
			if r.URL.Path == "/apps" && r.URL.Query().Get("view") != "kids" {
				title = "Apps"
				body = `<h1>Apps</h1>` + ViewNavigation("App views", "explore", []ViewLink{{Key: "explore", Label: "All apps", URL: "/apps"}, {Key: "mine", Label: "My apps", URL: "/apps?view=mine"}}, false)
			}
			if r.URL.Path == "/inbox" {
				title = "Inbox"
				body = `<h1>Inbox</h1>` + InboxControls("/inbox", "unread", "example", "csrf", "/mail?view=settings")
			}
			if r.URL.Path == "/agent" && r.URL.Query().Get("view") == "chats" {
				title = "Chats"
				body = `<h1>Chats</h1><p>Choose a conversation.</p>`
			}
			if r.URL.Path == "/agent/micro" {
				title = "Micro"
				body = `<div class="assistant-workspace"><div class="conversation is-active"><h1>Weather</h1><div id="responses" role="log"><section class="turn"><div class="answer"><p>Clear skies this afternoon.</p></div></section></div><div class="prompt-panel"><div class="prompt-welcome"><h1>Micro</h1></div><form id="command-form" data-account="navigation-test" data-path="/agent/micro"><label class="sr-only" for="command-input">Message</label><div class="composer"><textarea id="command-input" rows="1" placeholder="What do you need?"></textarea><button id="send">Send</button></div><p id="status"></p></form></div></div></div>`
			}
			w.Write([]byte(ConsoleHTML(title, body, &auth.Account{ID: "navigation-test"}, r.URL.RequestURI())))
		}
	}))
	defer server.Close()
	opts := append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(browser),
		chromedp.Flag("no-sandbox", false),
		chromedp.Flag("disable-dev-shm-usage", true),
		chromedp.WSURLReadTimeout(60*time.Second),
		chromedp.CombinedOutput(os.Stderr))
	alloc, cancel := chromedp.NewExecAllocator(context.Background(), opts...)
	defer cancel()
	ctx, cancel := chromedp.NewContext(alloc)
	defer cancel()
	ctx, cancel = context.WithTimeout(ctx, 90*time.Second)
	defer cancel()

	capture := func(name string) {
		if dir := os.Getenv("UI_SCREENSHOTS"); dir != "" {
			var image []byte
			if err := chromedp.Run(ctx, chromedp.CaptureScreenshot(&image)); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, name+".png"), image, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, width := range []int64{320, 390, 700, 701, 900, 1440} {
		var valid bool
		err := chromedp.Run(ctx,
			emulation.SetDeviceMetricsOverride(width, 844, 1, width <= 700),
			chromedp.Navigate(server.URL+"/home"),
			chromedp.WaitVisible("nav.runtime-navigation", chromedp.ByQuery),
			chromedp.Evaluate(`(()=>{const nav=document.querySelector('.runtime-navigation'),r=nav.getBoundingClientRect();return !!document.querySelector('header .ask-trigger') && !nav.querySelector('.ask-trigger') && [...nav.querySelectorAll(':scope > a, :scope > details > summary')].filter(a=>a.offsetWidth).map(a=>a.textContent).join(' ')===(innerWidth<=700?'Home Inbox Work Studio More':'Home Inbox Work Studio Agents Services') && [...document.querySelectorAll('.account-menu-links a')].every(a=>a.querySelector('svg')) && !document.querySelector('.mobile-menu-toggle,.mobile-drawer') && document.querySelector('.runtime-navigation [aria-current="page"]').textContent==='Home' && document.documentElement.scrollWidth<=innerWidth && (r.bottom<=innerHeight && r.left===0 && r.right<=innerWidth && getComputedStyle(nav).boxShadow==="none" && getComputedStyle(nav).borderRadius==="0px" && (innerWidth<=700 ? Math.abs(r.bottom-innerHeight)<1 && Math.abs(r.width-innerWidth)<1 && r.top>innerHeight/2 && document.querySelector('.page').getBoundingClientRect().left===0 : r.top===0 && Math.abs(r.height-innerHeight)<1 && nav.querySelector("a").getBoundingClientRect().top<80 && document.querySelector('.page').getBoundingClientRect().left>=r.right))})()`, &valid),
		)
		if err != nil {
			t.Fatal(err)
		}
		if !valid {
			t.Fatalf("navigation layout at %d", width)
		}
		capture(fmt.Sprintf("runtime-home-%d", width))
		if err := chromedp.Run(ctx, chromedp.Navigate(server.URL+"/inbox"),
			chromedp.Evaluate(`(()=>{const input=document.querySelector('.search-bar input[type=search]'),form=input.form,clear=form.querySelector('.ib-search-clear');return input.getAttribute('aria-label')==='Search your inbox' && input.value==='example' && form.method==='post' && clear.getAttribute('href')==='/inbox?filter=unread' && document.documentElement.scrollWidth<=innerWidth && form.getBoundingClientRect().right<=innerWidth})()`, &valid)); err != nil || !valid {
			t.Fatalf("Inbox search at %d: %v", width, err)
		}
		capture(fmt.Sprintf("runtime-inbox-search-%d", width))
		if err := chromedp.Run(ctx, chromedp.Navigate(server.URL+"/home")); err != nil {
			t.Fatal(err)
		}
		if width <= 700 {
			if err := chromedp.Run(ctx, chromedp.Click(".runtime-more summary", chromedp.ByQuery), chromedp.WaitVisible(`.runtime-more-links a[href="/services"]`, chromedp.ByQuery)); err != nil {
				t.Fatal(err)
			}
			if err := chromedp.Run(ctx, chromedp.Evaluate(`(()=>{const el=document.querySelector('.runtime-more-links'),r=el.getBoundingClientRect(),nav=document.querySelector('.runtime-navigation').getBoundingClientRect();return (innerWidth>700?r.bottom<=innerHeight:r.bottom<=nav.top+1)&&r.top>=0&&r.right<=innerWidth})()`, &valid)); err != nil || !valid {
				t.Fatalf("More menu at %d: %v", width, err)
			}
			if err := chromedp.Run(ctx, chromedp.KeyEvent(kb.Escape), chromedp.Evaluate(`!document.querySelector('.runtime-more').open && document.activeElement===document.querySelector('.runtime-more summary')`, &valid)); err != nil || !valid {
				t.Fatalf("More keyboard dismissal at %d: %v", width, err)
			}
			if err := chromedp.Run(ctx, chromedp.Click(".runtime-more summary", chromedp.ByQuery), chromedp.Click(`.runtime-more-links a[href="/agents"]`, chromedp.ByQuery), chromedp.WaitVisible(`.runtime-more[data-current="true"] summary`, chromedp.ByQuery)); err != nil {
				t.Fatalf("Agents via More at %d: %v", width, err)
			}
		}
		kidsLink := `main a[href="/home?view=kids"]`
		if err := chromedp.Run(ctx, chromedp.Navigate(server.URL+"/home")); err != nil {
			t.Fatal(err)
		}
		if _, err := chromedp.RunResponse(ctx, chromedp.Click(kidsLink, chromedp.ByQuery)); err != nil {
			t.Fatal(err)
		}
		if err := chromedp.Run(ctx, chromedp.Evaluate(`document.querySelector('h1').textContent==='Kids' && !!document.querySelector('.runtime-navigation a[href="/home"][aria-current="page"]') && !!document.querySelector('main nav[aria-label="Home views"]') && !!document.querySelector('main a[href="/home?view=kids"][aria-current="page"]')`, &valid)); err != nil || !valid {
			t.Fatalf("Kids navigation at %d: %v", width, err)
		}

		target := `.runtime-navigation > a[href="/agents"]`
		if width <= 700 {
			target = `.runtime-more-links a[href="/agents"]`
			if err := chromedp.Run(ctx, chromedp.Click(".runtime-more summary", chromedp.ByQuery)); err != nil {
				t.Fatal(err)
			}
		}
		_, err = chromedp.RunResponse(ctx, chromedp.Click(target, chromedp.ByQuery))
		if err != nil {
			t.Fatal(err)
		}
		err = chromedp.Run(ctx,
			chromedp.WaitReady(`.runtime-navigation a[href="/agents"][aria-current="page"]`, chromedp.ByQuery),
			chromedp.WaitVisible("h1", chromedp.ByQuery),
			chromedp.Navigate(server.URL+"/agent/micro"),
			chromedp.WaitReady(`.runtime-navigation a[href="/agents"][aria-current="page"]`, chromedp.ByQuery),
			chromedp.WaitVisible("#command-input"),
			chromedp.Evaluate(`(()=>{const box=document.querySelector('#command-form').getBoundingClientRect(),nav=document.querySelector('.runtime-navigation').getBoundingClientRect();return box.right<=innerWidth && (innerWidth<=700 ? box.bottom<=nav.top && box.left>=0 : box.left>=nav.right && box.bottom<=innerHeight)})()`, &valid),
		)
		if err != nil {
			t.Fatal(err)
		}
		if !valid {
			t.Fatalf("navigation covers composer at %d", width)
		}
		capture(fmt.Sprintf("runtime-chat-%d", width))
		if err := chromedp.Run(ctx, chromedp.Evaluate(`(()=>{
          const input=document.querySelector('#command-input');
          input.focus();input.value='long line\n'.repeat(80);input.dispatchEvent(new Event('input'));
          const full=input.clientHeight;
          document.body.style.setProperty('--workspace-height','340px');
          const compact=input.clientHeight;
          document.body.style.removeProperty('--workspace-height');
          return full>170 && compact===170 && input.scrollHeight>compact && input.clientHeight===full;
        })()`, &valid)); err != nil || !valid {
			t.Fatalf("composer must follow visible height at %d: %v", width, err)
		}
		if err := chromedp.Run(ctx,
			chromedp.Evaluate(`(()=>{const input=document.querySelector('#command-input');input.value='';input.dispatchEvent(new Event('input',{bubbles:true}))})()`, nil),
			chromedp.SendKeys("#command-input", "First line"), chromedp.KeyEvent(kb.Enter, chromedp.KeyModifiers(input.ModifierShift)), chromedp.SendKeys("#command-input", "Second line"),
			chromedp.Evaluate(`document.querySelector('#command-input').value==='First line\nSecond line'`, &valid),
		); err != nil || !valid {
			t.Fatalf("width %d: Shift+Enter must preserve the multiline draft: %v", width, err)
		}
	}
}
