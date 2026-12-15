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
	"mu/account"
	"mu/agent"
	"mu/home"
	"mu/inbox"
	"mu/internal/api"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/quota"
	"mu/internal/service"
	"mu/internal/thread"
	"mu/service/apps"
	"mu/service/contacts"
	"mu/service/docs"
	"mu/service/events"
	"mu/service/files"
	"mu/service/images"
	"mu/service/mail"
	"mu/service/news"
	"mu/studio"
	host402 "mu/x402"
	"strings"
)

func TestWorkspaceLayoutBrowser(t *testing.T) {
	chrome := os.Getenv("CHROME_PATH")
	if testing.Short() || chrome == "" {
		t.Skip("requires Chrome")
	}
	enabled, balance := quota.Enabled, quota.Balance
	quota.Enabled = func() bool { return true }
	quota.Balance = func(string) int { return 1234567 }
	defer func() { quota.Enabled, quota.Balance = enabled, balance }()
	const owner = "workspace_ui_fixture"
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true, Admin: true})
	defer auth.RemoveAccountForTest(owner)
	for _, spec := range []service.Spec{docs.Spec, files.Spec, contacts.Spec, images.Spec, news.Spec} {
		if _, ok := service.SpecFor(spec.Name); !ok {
			if err := service.Register(spec); err != nil {
				t.Fatal(err)
			}
		}
	}
	for i, name := range []string{"Shopping List", "Reading Practice", "Quiet Time", "An app with a long name that should wrap on a small phone", "Meal Planner", "Notes", "Video Playlists", "Weather Explorer", "Maths", "Spelling", "Drawing"} {
		if _, err := apps.CreateApp(owner, name, fmt.Sprintf("layout-app-%d", i), "A focused tool for everyday use.", "", "<p>Example</p>", "", 0, false); err != nil {
			t.Fatal(err)
		}
	}
	auth.SetAccountForTest(&auth.Account{ID: auth.OperatorID, Approved: true})
	defer auth.RemoveAccountForTest(auth.OperatorID)
	if _, err := apps.CreateApp(auth.OperatorID, "Drawing", "layout-kids-drawing", "", "kids", "<p>Draw</p>", "", 0, true); err != nil {
		t.Fatal(err)
	}
	var build apps.BuildResponse
	if err := (apps.Server{}).Build(service.WithAccount(context.Background(), owner), &apps.BuildRequest{Prompt: "Make a spelling game with spoken hints."}, &build); err != nil {
		t.Fatal(err)
	}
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
		case "/studio":
			studio.Handler(w, r)
		case "/@" + owner:
			inbox.PersonHandler(w, r)
		case "/home":
			home.Handler(w, r)
		case "/apps":
			apps.Handler(w, r)
		case "/agents":
			agent.RosterHandler(w, r)
		case "/services":
			api.ToolsPageHandler(w, r)
		case "/account":
			account.Account(w, r)
		case "/docs":
			docs.Handler(w, r)
		case "/files":
			files.Handler(w, r)
		case "/inbox":
			inbox.Handler(w, r)
		case "/mail":
			mail.Handler(w, r)
		case "/events":
			events.Handler(w, r)
		case "/agent", "/agent/micro":
			agent.ConsoleHandler(w, r)
		default:
			if strings.HasPrefix(r.URL.Path, "/apps/") {
				apps.Handler(w, r)
				return
			}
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
	for _, width := range []int64{320, 390, 768, 1440} {
		for _, route := range []string{"/@" + owner, "/apps", "/home", "/home?view=kids", "/studio", "/studio?view=builds", build.URL, "/home?view=feed&edit=1", "/account", "/services", "/agents", "/inbox", "/mail", "/mail?view=settings", "/events?view=settings", "/docs", "/files", "/agent/micro?new=1"} {
			if err := chromedp.Run(ctx, emulation.SetDeviceMetricsOverride(width, 900, 1, width < 600), chromedp.Navigate(srv.URL+route), chromedp.WaitVisible("main", chromedp.ByQuery)); err != nil {
				t.Fatal(err)
			}
			check := func() {
				t.Helper()
				var valid bool
				if err := chromedp.Run(ctx, chromedp.Evaluate(fmt.Sprintf(`(()=>{const n=document.querySelector('.runtime-navigation').getBoundingClientRect();return innerWidth===%d&&document.documentElement.scrollWidth<=%d+1&&n.left>=0&&n.right<=%d+1&&n.top>=0&&n.bottom<=900+1})()`, width, width, width), &valid)); err != nil {
					t.Fatal(err)
				}
				if !valid {
					t.Fatalf("%s at %dpx: viewport expanded or navigation escaped visible screen", route, width)
				}
			}
			check()
			if route == "/apps" || route == "/studio" {
				var fits bool
				if err := chromedp.Run(ctx, chromedp.Evaluate(`(()=>{
    const w=document.querySelector('header #head-wallet'),a=document.querySelector('header .account-menu'),b=document.querySelector('header .brand');
    const s=document.querySelector('header .head-studio');
    const mobile=innerWidth<=760;
    const bounds=b.closest('header').getBoundingClientRect(),brand=b.getBoundingClientRect();
    const controls=(mobile?[w,b,s,a]:[b,s,w,a]).map(el=>el.getBoundingClientRect());
    return s.pathname==='/studio' && s.hasAttribute('aria-current')===(location.pathname==='/studio') &&
      s.getAttribute('aria-label')==='Studio' && (s.querySelector('span').offsetWidth===0)===mobile &&
      w.pathname==='/account/topup' && w.getAttribute('aria-label')==='1,234,567 credits. Top up' &&
      w.innerText.trim()===(mobile?'1,234,567':'1,234,567 credits') &&
      Math.abs(brand.left+brand.right-bounds.left-bounds.right)<2 &&
      controls.slice(1).every((rect,i)=>rect.left>=controls[i].right) &&
      [s,w,a].every(el=>el.offsetWidth>=44 && el.offsetHeight>=44);
    })()`, &fits)); err != nil || !fits {
					t.Fatalf("credit link at %dpx: %v", width, err)
				}
			}
			if route == "/@"+owner {
				var aligned bool
				if err := chromedp.Run(ctx, chromedp.Evaluate(`(()=>{
 const link=document.querySelector('.ib-person .section-card-head a[href="/apps"]');
 if(!link)return false;
 const header=link.parentElement.getBoundingClientRect(),action=link.getBoundingClientRect();
 return Math.abs(header.right-action.right)<2 && action.left>link.previousElementSibling.getBoundingClientRect().right;
 })()`, &aligned)); err != nil || !aligned {
					t.Fatalf("Manage apps alignment at %dpx: %v", width, err)
				}
			}
			if route == build.URL || strings.HasPrefix(route, "/studio") {
				var valid bool
				if err := chromedp.Run(ctx, chromedp.Evaluate(`getComputedStyle(document.body).backgroundColor === 'rgb(250, 247, 239)' && getComputedStyle(document.querySelector('.record-card')).backgroundColor === 'rgb(255, 255, 255)' &&
					(location.pathname === '/studio' && !location.search ||
					!!document.querySelector('.studio-updates a[href="/inbox"]') && !!document.querySelector('#push-go') && [...document.querySelectorAll('.studio-updates button, .studio-updates a[href="/account#notifications"]')].some(el=>el.offsetWidth>0))`, &valid)); err != nil || !valid {
					t.Fatalf("Studio canvas or build updates missing on %s: %v", route, err)
				}
			}
			capture(fmt.Sprintf("workspace-%d-%s", width, strings.NewReplacer("/", "", "?", "-", "=", "-").Replace(route)))
			if route == "/home?view=kids" {
				var valid bool
				if err := chromedp.Run(ctx, chromedp.Evaluate(`(()=>{
					const player=document.querySelector('.home-launcher-main [data-kids-player]');
					const recent=document.querySelector('.home-widgets [data-kids-recent]');
					const apps=document.querySelector('.home-widgets [data-kids-catalogue]');
					const open=player.querySelector('a');
					const frame=player.querySelector('iframe');
					const inline=player.getBoundingClientRect();
					const side=apps.getBoundingClientRect();
					const layout=innerWidth<=760 ? side.top>=inline.bottom : side.left>=inline.right && inline.width>side.width;
					return layout && Math.abs(inline.width-player.parentElement.getBoundingClientRect().width)<1 &&
						recent.nextElementSibling===apps && player.querySelectorAll('a,button').length===1 &&
						open.textContent==='Open App' && open.pathname===new URL(frame.src).pathname;
				})()`, &valid)); err != nil || !valid {
					t.Fatalf("Kids layout and app link at %dpx: %v", width, err)
				}
			}
			if route == "/home?view=feed&edit=1" {
				var ok bool
				if err := chromedp.Run(ctx,
					emulation.SetFocusEmulationEnabled(true),
					chromedp.Focus(".feed-editor .check-label input", chromedp.ByQuery),
					chromedp.KeyEvent(" "),
					chromedp.Evaluate(`(() => {
						const grid = document.querySelector('.feed-editor-grid');
						const field = grid.querySelector('.check-label input');
						const columns = getComputedStyle(grid).gridTemplateColumns.split(' ').length;
						return columns === (innerWidth > 800 ? 2 : 1) &&
							field === document.activeElement && field.checked &&
							getComputedStyle(field).outlineStyle !== 'none';
					})()`, &ok),
				); err != nil || !ok {
					t.Fatalf("Feed settings controls at %dpx: %t (%v)", width, ok, err)
				}
			}
			if route == "/home" || route == "/services" {
				var verified bool
				expression := `(() => {
					const icons = [...document.querySelectorAll('.runtime-navigation svg')];
					if (icons.length !== 5 || icons.some(icon => getComputedStyle(icon).color !== getComputedStyle(icon.closest("a")).color)) return false;
					const apps = document.querySelector('#home-apps');
					if (apps) {
						const upcoming = document.querySelector('#home-events-card');
						const visibleApps = [...apps.querySelectorAll('.launcher-tile')].filter(tile => tile.getClientRects().length);
						const expected = innerWidth >= 1100 ? 10 : innerWidth > 760 ? 8 : 6;
						return visibleApps.length === expected && !!apps.querySelector('h4 a[href="/apps"]') &&
							!!upcoming?.querySelector('h4 a[href="/events"]') &&
							!upcoming.querySelector('a[href="/events?view=settings"]') &&
							!apps.querySelector('.section-link,.section-more');
					}
					const directory = [...document.querySelectorAll('.directory-card .service-icon')];
					return directory.length >= 5 &&
						new Set(directory.map(icon => getComputedStyle(icon).backgroundColor)).size >= 3;
				})()`
				if err := chromedp.Run(ctx, chromedp.Evaluate(expression, &verified)); err != nil || !verified {
					t.Fatalf("%s at %dpx: icon colors or card links differ from expected (%v)", route, width, err)
				}
			}
			if route == "/apps" {
				if err := chromedp.Run(ctx, chromedp.WaitVisible(`main a[href="/apps/generate"]`, chromedp.ByQuery)); err != nil {
					t.Fatal(err)
				}
				if err := chromedp.Run(ctx, chromedp.Click(".app-directory-card .action-menu summary", chromedp.ByQuery), chromedp.WaitVisible(".app-directory-card .action-menu-items", chromedp.ByQuery)); err != nil {
					t.Fatal(err)
				}
				check()
				capture(fmt.Sprintf("workspace-%d-app-actions", width))
				var contained bool
				if err := chromedp.Run(ctx, chromedp.Evaluate(`(()=>{const r=document.querySelector('.app-directory-card .action-menu[open] .action-menu-items').getBoundingClientRect();return r.left>=0&&r.right<=innerWidth})()`, &contained)); err != nil {
					t.Fatal(err)
				}
				if !contained {
					t.Fatal("App action menu escapes screen")
				}
				if err := chromedp.Run(ctx, chromedp.Click("h1", chromedp.ByQuery), chromedp.WaitVisible("[data-app-sort]", chromedp.ByQuery)); err != nil {
					t.Fatal(err)
				}
				check()
				if err := chromedp.Run(ctx, chromedp.Click(`button[name="category"][value="kids"]`, chromedp.ByQuery), chromedp.WaitVisible(`button[aria-pressed="true"][value="kids"]`, chromedp.ByQuery)); err != nil {
					t.Fatal(err)
				}
				if _, err := chromedp.RunResponse(ctx, chromedp.Evaluate(`setTimeout(()=>{const sort=document.querySelector('[data-app-sort]');sort.value='name';sort.dispatchEvent(new Event('change',{bubbles:true}));},0)`, nil)); err != nil {
					t.Fatal(err)
				}
				var location string
				if err := chromedp.Run(ctx, chromedp.Location(&location)); err != nil || !strings.HasSuffix(location, "/apps?category=kids&sort=name") {
					t.Fatalf("app sort did not retain the category: %q, %v", location, err)
				}

				check()
				capture(fmt.Sprintf("workspace-%d-apps-empty", width))
			}
			if route == "/mail" || route == "/mail?view=settings" {
				var controls bool
				if err := chromedp.Run(ctx, chromedp.Evaluate(`(() => {
					const main = document.querySelector('main');
					if ([...main.querySelectorAll('summary')].some(summary => /Mail (options|settings)/.test(summary.textContent))) return false;
					if (location.search) {
						return !!main.querySelector('a[href="/mail"]') && !!main.querySelector('#gmail') &&
							!!main.querySelector('code') && !!main.querySelector('#allowed-sender');
					}
					return !!main.querySelector('a[href="/mail?view=settings"]') && !main.querySelector('#allowed-sender');
				})()`, &controls)); err != nil || !controls {
					t.Fatalf("%s at %dpx: unexpected mail settings layout (%v)", route, width, err)
				}
			}
			if route == "/account" {
				var flat bool
				if err := chromedp.Run(ctx, chromedp.Evaluate(`[...document.querySelectorAll('.account-group>.card')].every(e=>getComputedStyle(e).boxShadow==='none')`, &flat)); err != nil {
					t.Fatal(err)
				}
				if !flat {
					t.Fatal("Account settings must not nest raised cards")
				}
			}
		}
	}
	for i, title := range []string{"School concert", "Dinner with friends", "Train to London"} {
		if _, err := events.Create(owner, title, time.Now().Add(time.Duration(6+24*i)*time.Hour), ""); err != nil {
			t.Fatal(err)
		}
	}
	var layout struct {
		Fits    bool
		Bottoms []float64
		Tops    []float64
		Width   int
	}
	if err := chromedp.Run(ctx,
		emulation.SetDeviceMetricsOverride(1280, 720, 1, false),
		chromedp.Navigate(srv.URL+"/home"),
		chromedp.Evaluate(`localStorage.setItem('mu-recent:workspace_ui_fixture',JSON.stringify([0,1,2,3].map(i=>({kind:'app',title:'App '+i,url:'/apps/layout-app-'+i}))))`, nil),
		chromedp.Reload(),
		chromedp.WaitVisible("#home-recent .recent-row:nth-child(4)", chromedp.ByQuery),
		chromedp.Evaluate(`(() => {
			const cards = ['home-apps','home-recent','home-events-card','home-inbox-preview'];
			const apps = [...document.querySelectorAll('#home-apps .launcher-tile')];
			const bottoms = cards.map(id => document.getElementById(id).getBoundingClientRect().bottom);
			const tops = apps.map(tile=>tile.getBoundingClientRect().top);
			const left = document.querySelector('.home-launcher-main').getBoundingClientRect();
			const right = document.querySelector('.home-widgets').getBoundingClientRect();
			return {fits: !document.getElementById('home-notes') && left.width > 0 && left.right <= right.left && bottoms.every(bottom=>bottom<=innerHeight) && apps.length===10 && new Set(tops).size===2 && document.documentElement.scrollWidth<=innerWidth,bottoms,tops,width:document.documentElement.scrollWidth};
		})()`, &layout),
	); err != nil || !layout.Fits {
		capture("workspace-1280-compact-home")
		t.Fatalf("Home cards should all fit at 1280x720: %+v (%v)", layout, err)
	}
	capture("workspace-1280-compact-home")

}
