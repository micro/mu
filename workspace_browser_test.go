// SPDX-License-Identifier: Apache-2.0
package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
)

// TestWorkspaceOnboardingBrowser drives the released program, not a handler
// fixture or an injected session. Only the child server's disposable HOME is
// used. A model, API key, mail account and catalogue are not prerequisites.
func TestWorkspaceOnboardingBrowser(t *testing.T) {
	binary := os.Getenv("MU_TEST_BINARY")
	browser := os.Getenv("CHROME_PATH")
	if testing.Short() || binary == "" || browser == "" {
		t.Skip("requires MU_TEST_BINARY and CHROME_PATH (see scripts/test-workspace.sh)")
	}
	binary, err := filepath.Abs(binary)
	if err != nil {
		t.Fatal(err)
	}
	browser, err = filepath.Abs(browser)
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	listener.Close()
	origin := "http://" + address

	var process *exec.Cmd
	start := func() {
		t.Helper()
		log, err := os.CreateTemp(home, "runtime-*.log")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { log.Close() })
		process = exec.Command(binary, "--serve", "--address", address)
		process.Dir = home
		// Do not inherit the developer's provider credentials or Mu settings.
		process.Env = []string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), "BLOG_DIGESTS=off"}
		process.Stdout, process.Stderr = log, log
		if err := process.Start(); err != nil {
			t.Fatal(err)
		}
		client := &http.Client{Timeout: time.Second}
		defer client.CloseIdleConnections()
		deadline := time.Now().Add(45 * time.Second)
		for time.Now().Before(deadline) {
			if resp, err := client.Get(origin + "/login"); err == nil {
				resp.Body.Close()
				if resp.StatusCode == 200 {
					return
				}
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatal("fresh runtime never became ready")
	}
	stop := func() {
		if process != nil {
			_ = process.Process.Kill()
			_ = process.Wait()
			process = nil
		}
	}
	t.Cleanup(stop)
	start()

	opts := append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(browser), chromedp.Flag("no-sandbox", false), chromedp.Flag("disable-dev-shm-usage", true))
	alloc, cancelAlloc := chromedp.NewExecAllocator(context.Background(), opts...)
	defer cancelAlloc()
	ctx, cancelBrowser := chromedp.NewContext(alloc)
	defer cancelBrowser()
	ctx, cancel := context.WithTimeout(ctx, 150*time.Second)
	defer cancel()
	if err := chromedp.Run(ctx); err != nil {
		t.Fatal(err)
	}
	run := func(step string, actions ...chromedp.Action) {
		t.Helper()
		stepCtx, cancelStep := context.WithTimeout(ctx, 15*time.Second)
		defer cancelStep()
		if err := chromedp.Run(stepCtx, actions...); err != nil {
			var location, body string
			diag, cancelDiag := context.WithTimeout(ctx, 3*time.Second)
			defer cancelDiag()
			_ = chromedp.Run(diag, chromedp.Location(&location), chromedp.Text("body", &body, chromedp.ByQuery))
			if len(body) > 500 {
				body = body[:500]
			}
			t.Fatalf("%s: %v; page %s: %s", step, err, location, body)
		}
	}
	screenshot := func(name string) {
		t.Helper()
		dir := os.Getenv("UI_SCREENSHOTS")
		if dir == "" {
			return
		}
		var image []byte
		run("capture "+name, chromedp.CaptureScreenshot(&image))
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "onboarding-"+name+".png"), image, 0600); err != nil {
			t.Fatal(err)
		}
	}
	const username, password = "workspace_admin", "local-fixture-only-password"
	const member, memberPassword = "workspace_member", "local-member-fixture-password"
	nav := func(path string) string { return ".runtime-navigation a[href=\"" + path + "\"]" }
	run("fresh first-run setup", emulation.SetDeviceMetricsOverride(390, 844, 1, true), chromedp.Navigate(origin+"/"),
		chromedp.WaitVisible("input[name=username]", chromedp.ByQuery),
		chromedp.Poll(`location.pathname === '/setup' && document.querySelector('select[name=provider]')?.value === 'later' && document.querySelector('[data-ai-connection-fields]')?.hidden`, nil, chromedp.WithPollingTimeout(5*time.Second)))
	screenshot("setup-mobile")
	// The optional provider controls stay reachable and their labels remain visible.
	// A missing key is a local validation error, not a call to a paid provider.
	run("inspect optional model setup", chromedp.Evaluate(`(() => { const select = document.querySelector('select[name=provider]'); select.value = 'aimlapi'; select.dispatchEvent(new Event('change', {bubbles:true})); })()`, nil),
		chromedp.WaitVisible("input[name=key]", chromedp.ByQuery),
		chromedp.SendKeys("input[name=username]", username, chromedp.ByQuery),
		chromedp.SendKeys("input[name=password]", password, chromedp.ByQuery),
		chromedp.Click("form[action='/setup'] button[type=submit]", chromedp.ByQuery),
		chromedp.WaitVisible("[role=alert]", chromedp.ByQuery),
		chromedp.Poll(`document.querySelector('select[name=provider]')?.value === 'aimlapi' && document.querySelector('input[name=username]').value === 'workspace_admin' && document.querySelector('input[name=password]').value === ''`, nil, chromedp.WithPollingTimeout(5*time.Second)))
	run("choose to configure model later", chromedp.Evaluate(`(() => { const select = document.querySelector('select[name=provider]'); select.value = 'later'; select.dispatchEvent(new Event('change', {bubbles:true})); })()`, nil),
		chromedp.Poll(`document.querySelector('[data-ai-connection-fields]')?.hidden`, nil, chromedp.WithPollingTimeout(5*time.Second)))
	run("create administrator without a model",
		chromedp.SendKeys("input[name=password]", password, chromedp.ByQuery),
		chromedp.Click("form[action='/setup'] button[type=submit]", chromedp.ByQuery),
		chromedp.WaitVisible("[data-home-workspace]", chromedp.ByQuery),
		chromedp.Poll(`location.pathname === '/home' && !!document.querySelector('[data-home-workspace] [data-ask-open]') && !document.querySelector('#command-form')`, nil, chromedp.WithPollingTimeout(5*time.Second)))
	screenshot("home-mobile")
	run("inspect unavailable assistant",
		chromedp.Click("[data-home-workspace] [data-ask-open]", chromedp.ByQuery),
		chromedp.Poll(`(() => {
			const panel = document.querySelector('[data-ask-panel]');
			const doc = panel?.querySelector('[data-ask-frame]')?.contentDocument;
			const notice = doc?.querySelector('[data-agent-unavailable]');
			return !!panel && !panel.hidden && !!notice && notice.innerText.includes('No model is configured') &&
				!doc.querySelector('#command-form') && !!notice.querySelector('a[href="/admin/config"]');
		})()`, nil, chromedp.WithPollingTimeout(5*time.Second)),
		chromedp.Click("[data-ask-close]", chromedp.ByQuery))
	for _, entry := range []struct{ url, path, label string }{
		{"/inbox", "/inbox", "Inbox"}, {"/agents", "/agents", "Agents"}, {"/apps", "/apps", "Apps"},
	} {
		run("open "+entry.label, chromedp.Click(nav(entry.url), chromedp.ByQuery),
			chromedp.WaitVisible(nav(entry.url)+"[aria-current=page]", chromedp.ByQuery),
			chromedp.Poll(fmt.Sprintf("location.pathname === %q", entry.path), nil, chromedp.WithPollingTimeout(5*time.Second)))
		screenshot(strings.ToLower(entry.label) + "-mobile")
	}
	for _, width := range []int{390, 1440} {
		run("service card widths and navigation", emulation.SetDeviceMetricsOverride(int64(width), 844, 1, width == 390),
			chromedp.Navigate(origin+"/services"), chromedp.WaitVisible(".service-directory .directory-card", chromedp.ByQuery),
			chromedp.Poll(`(() => {
			  const rows = [...document.querySelectorAll('.service-directory .directory-card:not([hidden])')];
			  return rows.length > 2 && rows.every(r => Math.abs(r.getBoundingClientRect().width - rows[0].getBoundingClientRect().width) < 1);
			})()`, nil, chromedp.WithPollingTimeout(5*time.Second)))
		screenshot(fmt.Sprintf("services-%d", width))
		for _, path := range []string{"/contacts", "/groups"} {
			run("open canonical service page", chromedp.Navigate(origin+path),
				chromedp.Poll(`!!document.querySelector('.runtime-navigation a[href="/services"][aria-current="page"]') && !document.querySelector('nav[aria-label="Inbox sections"]')`, nil, chromedp.WithPollingTimeout(5*time.Second)))
		}
		run("Inbox owns only communication views", chromedp.Navigate(origin+"/inbox"),
			chromedp.Poll(`document.querySelectorAll('nav[aria-label="Inbox sections"] a').length === 2`, nil, chromedp.WithPollingTimeout(5*time.Second)))
		run("Library All has no duplicated actions", chromedp.Navigate(origin+"/home/library"), chromedp.Poll(`!!document.querySelector('main nav[aria-label="Library type"]') && ![...document.querySelectorAll('main .view-controls a')].some(a=>/^(Open |Manage apps|New app)/.test(a.textContent)) && !document.querySelector('main').textContent.includes('Your workspace is asleep') && document.documentElement.scrollWidth <= innerWidth`, nil, chromedp.WithPollingTimeout(5*time.Second)))
		run("Library Apps links to its own service", chromedp.Navigate(origin+"/home?view=library&type=app"), chromedp.WaitVisible(`main a[href="/apps?view=mine"]`, chromedp.ByQuery), chromedp.WaitVisible(`main a[href="/apps/generate"]`, chromedp.ByQuery), chromedp.Poll(`!document.querySelector('main a[href^="/studio"]')`, nil, chromedp.WithPollingTimeout(5*time.Second)))
		run("Return to Library All", chromedp.Navigate(origin+"/home/library"))
		screenshot(fmt.Sprintf("library-%d", width))
		run("Library notes links to creation", chromedp.Click(`a[href="/home?view=library&type=note"]`, chromedp.ByQuery), chromedp.WaitVisible(`main a[href="/notes?new=1"]`, chromedp.ByQuery))
		run("follow Library creation link", chromedp.Click(`main a[href="/notes?new=1"]`, chromedp.ByQuery), chromedp.WaitVisible(`main input[name="title"]`, chromedp.ByQuery), chromedp.Poll(`location.pathname==='/notes' && new URLSearchParams(location.search).get('new')==='1'`, nil, chromedp.WithPollingTimeout(5*time.Second)))

	}
	const socialComposerLink = "#home-social a[href='/social#social-form']"
	run("find native Social composer in Feed", chromedp.Navigate(origin+"/home?view=feed"), chromedp.WaitVisible(socialComposerLink, chromedp.ByQuery))
	// RunResponse waits for the document navigation initiated by the actual
	// click. Polling immediately after Click can bind to the outgoing document's
	// execution context, which Chrome destroys during navigation.
	run("open native Social composer from Feed", chromedp.ActionFunc(func(ctx context.Context) error {
		_, err := chromedp.RunResponse(ctx, chromedp.Click(socialComposerLink, chromedp.ByQuery))
		return err
	}), chromedp.WaitVisible("#social-content", chromedp.ByQuery), chromedp.Poll(`location.pathname === '/social' && location.hash === '#social-form' && document.readyState === 'complete' && !!document.querySelector('#social-content')`, nil, chromedp.WithPollingTimeout(5*time.Second)))
	// Wait for the destination document before submitting; a node from the
	// previous navigation can otherwise become stale between CDP actions.
	run("publish a native update", chromedp.Evaluate(`(() => {
		const field = document.querySelector('#social-content');
		field.value = 'A useful update from this local workspace.';
		field.dispatchEvent(new Event('input', {bubbles:true}));
		field.form.requestSubmit(field.form.querySelector('button[type=submit]'));
		return true;
	})()`, nil), chromedp.WaitVisible(".social-post", chromedp.ByQuery), chromedp.Poll(`document.querySelector('.social-post')?.textContent.includes('A useful update from this local workspace.')`, nil, chromedp.WithPollingTimeout(5*time.Second)))
	run("view published update in Feed", chromedp.Navigate(origin+"/home?view=feed"), chromedp.Poll(`document.querySelector('#home-social')?.textContent.includes('A useful update from this local workspace.')`, nil, chromedp.WithPollingTimeout(5*time.Second)))
	screenshot("social-feed")
	run("open author from Feed", chromedp.Click("#home-social a[href='/@"+username+"']", chromedp.ByQuery), chromedp.WaitVisible(".ib-person", chromedp.ByQuery), chromedp.Poll(`location.pathname === '/@workspace_admin' && document.querySelector('.ib-person').textContent.includes('A useful update from this local workspace.')`, nil, chromedp.WithPollingTimeout(5*time.Second)))
	run("inspect mobile author page", emulation.SetDeviceMetricsOverride(390, 844, 1, true), chromedp.Poll(`document.documentElement.scrollWidth <= innerWidth`, nil, chromedp.WithPollingTimeout(5*time.Second)))
	screenshot("publications-mobile")
	run("write a public blog post", chromedp.Navigate(origin+"/blog?write=true"), chromedp.WaitVisible("#post-content", chromedp.ByQuery), chromedp.SendKeys("#post-title", "Public fixture article", chromedp.ByQuery), chromedp.SendKeys("#post-content", "This is a longer article published for the local profile regression test.", chromedp.ByQuery), chromedp.Click("#blog-form button[type=submit]", chromedp.ByQuery), chromedp.WaitVisible(".editorial-entry", chromedp.ByQuery))
	run("write a private draft", chromedp.Navigate(origin+"/blog?write=true"), chromedp.WaitVisible("#post-content", chromedp.ByQuery), chromedp.SendKeys("#post-title", "Private fixture draft", chromedp.ByQuery), chromedp.SendKeys("#post-content", "This is a private draft that must not appear in the public profile.", chromedp.ByQuery), chromedp.SetValue("#post-visibility", "private", chromedp.ByQuery), chromedp.Click("#blog-form button[type=submit]", chromedp.ByQuery), chromedp.Sleep(300*time.Millisecond))
	run("profile contains public work only", chromedp.Navigate(origin+"/@"+username), chromedp.Poll(`document.querySelector('.ib-person')?.textContent.includes('Public fixture article') && !document.querySelector('.ib-person')?.textContent.includes('Private fixture draft')`, nil, chromedp.WithPollingTimeout(5*time.Second)))
	screenshot("publications-and-blog-mobile")

	run("restore phone viewport", emulation.SetDeviceMetricsOverride(390, 844, 1, true))
	run("preserve legacy Chats deep links", chromedp.Navigate(origin+"/agent?view=chats&agent=micro"),
		chromedp.WaitVisible(nav("/agents")+"[aria-current=page]", chromedp.ByQuery),
		chromedp.Poll(`location.pathname === '/chats' && new URLSearchParams(location.search).get('agent') === 'micro' && !new URLSearchParams(location.search).has('view')`, nil, chromedp.WithPollingTimeout(5*time.Second)))
	run("preserve legacy New chat deep links", chromedp.Navigate(origin+"/agent?view=new-chat&group=new"),
		chromedp.WaitVisible("input[name=name]", chromedp.ByQuery),
		chromedp.Poll(`location.pathname === '/chats/new' && new URLSearchParams(location.search).get('group') === 'new' && !new URLSearchParams(location.search).has('view')`, nil, chromedp.WithPollingTimeout(5*time.Second)))
	run("open private app editor", chromedp.Navigate(origin+"/apps/new"),
		chromedp.WaitVisible("#new-app-code", chromedp.ByQuery))
	screenshot("app-editor-mobile")
	run("fill private app editor",
		chromedp.SendKeys("form[action='/apps/new'] input[name=name]", "Workspace fixture", chromedp.ByQuery),
		chromedp.SetValue("#new-app-code", "<h1>Workspace fixture</h1>", chromedp.ByQuery))
	run("submit private app editor", chromedp.Click("form[action='/apps/new'] button[type=submit]", chromedp.ByQuery),
		chromedp.WaitReady("#app-frame", chromedp.ByQuery))
	run("verify private app", chromedp.WaitVisible("#app-frame", chromedp.ByQuery),
		chromedp.WaitVisible("a[href='/apps/workspace-fixture/edit']", chromedp.ByQuery),
		chromedp.Poll(`location.pathname === '/apps/workspace-fixture' && document.querySelector('#app-frame').src.includes('raw=1')`, nil, chromedp.WithPollingTimeout(5*time.Second)))
	screenshot("app-mobile")
	run("return from app to Home", chromedp.Navigate(origin+"/home"),
		chromedp.WaitVisible("[data-home-workspace]", chromedp.ByQuery))
	run("log out via menu", chromedp.Click(".account-menu summary", chromedp.ByQuery),
		chromedp.WaitVisible(".account-menu-links a[href='/logout']", chromedp.ByQuery),
		chromedp.Click(".account-menu-links a[href='/logout']", chromedp.ByQuery),
		chromedp.WaitVisible("header a[href='/signup']", chromedp.ByQuery))
	screenshot("start-mobile")
	run("guest sees only public author content", chromedp.Navigate(origin+"/@"+username), chromedp.WaitVisible(".ib-person", chromedp.ByQuery), chromedp.Poll(`document.querySelector('.ib-person').textContent.includes('Public fixture article') && document.querySelector('.ib-person').textContent.includes('A useful update from this local workspace.') && !/Private fixture draft|Workspace fixture|Here now|Edit profile|Add status|Conversations with/.test(document.querySelector('.ib-person').textContent)`, nil, chromedp.WithPollingTimeout(5*time.Second)))
	screenshot("public-author-guest-mobile")
	run("return to landing", chromedp.Navigate(origin+"/"), chromedp.WaitVisible("header a[href='/signup']", chromedp.ByQuery))
	run("open signup", chromedp.Click("header a[href='/signup']", chromedp.ByQuery),
		chromedp.WaitVisible("form#signup input#id", chromedp.ByQuery))
	screenshot("signup-mobile")
	// This is the local, first-party arithmetic challenge rendered by Mu. No
	// CAPTCHA service, fake account hook or real third-party site is involved.
	var question string
	run("read signup challenge", chromedp.Text("label[for=captcha]", &question, chromedp.ByQuery))
	var a, b int
	if _, err := fmt.Sscanf(strings.TrimSpace(question), "What is %d + %d?", &a, &b); err != nil {
		t.Fatal("unexpected local signup challenge", question, err)
	}
	run("create member from the real signup form", chromedp.SendKeys("form#signup input#id", member, chromedp.ByQuery),
		chromedp.SendKeys("form#signup input#secret", memberPassword, chromedp.ByQuery),
		chromedp.SendKeys("#captcha", strconv.Itoa(a+b), chromedp.ByQuery),
		chromedp.Click("form#signup button:not([type=button])", chromedp.ByQuery),
		chromedp.WaitVisible("[data-home-workspace]", chromedp.ByQuery),
		chromedp.Poll(`location.pathname === '/home' && !document.querySelector('.account-menu-links a[href="/admin"]')`, nil, chromedp.WithPollingTimeout(5*time.Second)))
	run("start a direct conversation", chromedp.Click(nav("/inbox"), chromedp.ByQuery), chromedp.Click(`main a[href="/inbox?view=chats"]`, chromedp.ByQuery),
		chromedp.WaitVisible("a[href='/chats/new']", chromedp.ByQuery),
		chromedp.Click("a[href='/chats/new']", chromedp.ByQuery),
		chromedp.WaitVisible("input[name=person]", chromedp.ByQuery),
		chromedp.SendKeys("input[name=person]", username, chromedp.ByQuery),
		chromedp.Click("button[value=person]", chromedp.ByQuery),
		chromedp.WaitVisible("#chat-form", chromedp.ByQuery),
		chromedp.Poll(`location.pathname === '/chat' && new URLSearchParams(location.search).get('id')?.startsWith('dm_')`, nil, chromedp.WithPollingTimeout(5*time.Second)),
		chromedp.WaitVisible(nav("/inbox")+"[aria-current=page]", chromedp.ByQuery))
	run("unapproved member sees the existing posting boundary",
		chromedp.Poll(`document.body.innerText.includes('ask the server administrator to approve your account')`, nil, chromedp.WithPollingTimeout(5*time.Second)))
	run("return to the saved direct conversation", chromedp.Click(nav("/inbox"), chromedp.ByQuery), chromedp.Click(`main a[href="/inbox?view=chats"]`, chromedp.ByQuery),
		chromedp.WaitVisible("a.conversation-row[href^='/chat?id=dm_']", chromedp.ByQuery))
	screenshot("chats-member-mobile")
	run("member cannot author apps by default", chromedp.Navigate(origin+"/apps/new"),
		chromedp.Poll(`document.body.innerText.includes('App authoring is managed by the operator')`, nil, chromedp.WithPollingTimeout(5*time.Second)))
	run("inspect desktop workspace", emulation.SetDeviceMetricsOverride(1440, 900, 1, false),
		chromedp.Navigate(origin+"/home"), chromedp.WaitVisible("[data-home-workspace]", chromedp.ByQuery),
		chromedp.WaitVisible(nav("/studio"), chromedp.ByQuery))
	screenshot("home-desktop")
	run("log out", chromedp.Click(".account-menu summary", chromedp.ByQuery),
		chromedp.Click(".account-menu-links a[href='/logout']", chromedp.ByQuery),
		chromedp.WaitVisible("header a[href='/signup']", chromedp.ByQuery))
	run("sign in as administrator to send a message", chromedp.Navigate(origin+"/login?redirect=%2Fchats"),
		chromedp.WaitVisible("form#login #id", chromedp.ByQuery),
		chromedp.SendKeys("form#login #id", username, chromedp.ByQuery),
		chromedp.SendKeys("form#login #secret", password, chromedp.ByQuery),
		chromedp.Click("form#login button:not([type=button])", chromedp.ByQuery),
		chromedp.WaitVisible("a.conversation-row[href^='/chat?id=dm_']", chromedp.ByQuery),
		chromedp.Click("a.conversation-row[href^='/chat?id=dm_']", chromedp.ByQuery),
		chromedp.WaitVisible("#chat-form #prompt", chromedp.ByQuery),
		chromedp.Poll(`document.querySelector('#chat-form button').disabled === false`, nil, chromedp.WithPollingTimeout(5*time.Second)))
	run("send and acknowledge a local chat message", chromedp.SendKeys("#chat-form #prompt", "Hello from this workspace", chromedp.ByQuery),
		chromedp.Click("#chat-form button", chromedp.ByQuery),
		chromedp.Poll(`document.querySelector('#chat-form #prompt').value === '' && document.querySelector('#messages').textContent.includes('Hello from this workspace')`, nil, chromedp.WithPollingTimeout(5*time.Second)))
	screenshot("direct-chat-desktop")
	// This is the existing administrator trust decision, not an automatic
	// exemption from anti-abuse rules or an account credit grant.
	chromedp.ListenTarget(ctx, func(event interface{}) {
		if dialog, ok := event.(*page.EventJavascriptDialogOpening); ok && strings.HasPrefix(dialog.Message, "Mark this account as trusted?") {
			go func() { _ = chromedp.Run(ctx, page.HandleJavaScriptDialog(true)) }()
		}
	})
	run("open member management from Admin", chromedp.Click(".account-menu summary", chromedp.ByQuery),
		chromedp.Click(".account-menu-links a[href='/admin']", chromedp.ByQuery),
		chromedp.WaitVisible("a[href='/admin/backup']", chromedp.ByQuery),
		chromedp.Click("a[href='/admin/backup']", chromedp.ByQuery),
		chromedp.WaitVisible("form.form-action.d-inline button", chromedp.ByQuery),
		chromedp.Poll(`document.body.innerText.includes('Full server archive') && document.body.innerText.includes('Not configured. Everything above is on the same disk')`, nil, chromedp.WithPollingTimeout(5*time.Second)))
	screenshot("admin-backups")
	run("open member management", chromedp.Navigate(origin+"/admin"),
		chromedp.WaitVisible("a[href='/admin/users']", chromedp.ByQuery),
		chromedp.Click("a[href='/admin/users']", chromedp.ByQuery),
		chromedp.WaitVisible("details:has(a[href='/@workspace_member']) summary", chromedp.ByQuery),
		chromedp.Click("details:has(a[href='/@workspace_member']) summary .user-identity", chromedp.ByQuery),
		chromedp.WaitVisible("form:has(input[name=user_id][value=workspace_member]):has(input[name=action][value=approve]) button", chromedp.ByQuery))
	screenshot("admin-member-approval")
	run("approve the member explicitly", chromedp.Click("form:has(input[name=user_id][value=workspace_member]):has(input[name=action][value=approve]) button", chromedp.ByQuery),
		chromedp.WaitVisible("details:has(a[href='/@workspace_member']) summary .count-badge.info", chromedp.ByQuery))
	run("log out administrator", chromedp.Click(".account-menu summary", chromedp.ByQuery),
		chromedp.Click(".account-menu-links a[href='/logout']", chromedp.ByQuery),
		chromedp.WaitVisible("header a[href='/signup']", chromedp.ByQuery))
	stop()
	start()
	run("sign in after restart with a return destination", chromedp.Navigate(origin+"/login?redirect=%2Fagent%3Fview%3Dchats"),
		chromedp.WaitVisible("form#login #id", chromedp.ByQuery))
	screenshot("login-desktop")
	run("return to saved member conversation", chromedp.SendKeys("form#login #id", member, chromedp.ByQuery),
		chromedp.SendKeys("form#login #secret", memberPassword, chromedp.ByQuery),
		chromedp.Click("form#login button:not([type=button])", chromedp.ByQuery),
		chromedp.WaitVisible("a.conversation-row[href^='/chat?id=dm_']", chromedp.ByQuery))
	run("read the restored direct message", chromedp.Click("a.conversation-row[href^='/chat?id=dm_']", chromedp.ByQuery),
		chromedp.WaitVisible("#messages", chromedp.ByQuery),
		chromedp.Poll(`document.querySelector('#messages').textContent.includes('Hello from this workspace')`, nil, chromedp.WithPollingTimeout(5*time.Second)))
	run("approved member can reply after restart", chromedp.WaitVisible("#chat-form #prompt", chromedp.ByQuery),
		chromedp.Poll(`document.querySelector('#chat-form button').disabled === false`, nil, chromedp.WithPollingTimeout(5*time.Second)),
		chromedp.SendKeys("#chat-form #prompt", "Reply from the member", chromedp.ByQuery),
		chromedp.Click("#chat-form button", chromedp.ByQuery),
		chromedp.Poll(`document.querySelector('#chat-form #prompt').value === '' && document.querySelector('#messages').textContent.includes('Reply from the member')`, nil, chromedp.WithPollingTimeout(5*time.Second)))
	run("member cannot open administrator's private app", chromedp.Navigate(origin+"/apps/workspace-fixture"),
		chromedp.Poll(`document.body.innerText.includes('404 page not found') && !document.querySelector('#app-frame')`, nil, chromedp.WithPollingTimeout(5*time.Second)))
	run("log out member", chromedp.Navigate(origin+"/home"), chromedp.WaitVisible("[data-home-workspace]", chromedp.ByQuery), chromedp.Click(".account-menu summary", chromedp.ByQuery),
		chromedp.Click(".account-menu-links a[href='/logout']", chromedp.ByQuery),
		chromedp.WaitVisible("header a[href='/signup']", chromedp.ByQuery))
	run("sign in as owner with app destination", chromedp.Navigate(origin+"/login?redirect=%2Fapps%2Fworkspace-fixture"),
		chromedp.WaitVisible("form#login #id", chromedp.ByQuery),
		chromedp.SendKeys("form#login #id", username, chromedp.ByQuery),
		chromedp.SendKeys("form#login #secret", password, chromedp.ByQuery),
		chromedp.Click("form#login button:not([type=button])", chromedp.ByQuery),
		chromedp.WaitVisible("#app-frame", chromedp.ByQuery),
		chromedp.WaitVisible("a[href='/apps/workspace-fixture/edit']", chromedp.ByQuery))
	run("find the owner's account export", chromedp.Navigate(origin+"/home"),
		chromedp.WaitVisible("[data-home-workspace]", chromedp.ByQuery),
		chromedp.Click(".account-menu summary", chromedp.ByQuery),
		chromedp.Click(".account-menu-links a[href='/account']", chromedp.ByQuery),
		chromedp.WaitVisible("#data form[action='/account/export'] button", chromedp.ByQuery))
	screenshot("account-export")
}
