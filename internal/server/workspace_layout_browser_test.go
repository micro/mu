package server

import (
	"context"
	"encoding/json"
	"fmt"
	"mu/internal/site"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
	"mu/account"
	"mu/admin"
	"mu/agent"
	"mu/home"
	"mu/inbox"
	"mu/internal/api"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/service"
	"mu/internal/thread"
	"mu/internal/tool"
	"mu/internal/usage"
	"mu/internal/userdb"
	"mu/service/apps"
	"mu/service/contacts"
	"mu/service/docs"
	"mu/service/events"
	"mu/service/files"
	"mu/service/images"
	"mu/service/mail"
	"mu/service/news"
	"mu/service/search"
	"mu/studio"
	"mu/work"
	host402 "mu/x402"
	"mu/x402/payment"
	"strings"
)

func TestWorkspaceLayoutBrowser(t *testing.T) {
	chrome := os.Getenv("CHROME_PATH")
	if testing.Short() || chrome == "" {
		t.Skip("requires Chrome")
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("MU_CATALOGUE_DIR", "")
	t.Setenv("MU_PUBLIC_HOME", "full") // Includes the public reference footer.
	t.Setenv("X402_PAY_TO", "0x"+strings.Repeat("c", 40))
	const owner = "workspace_ui_fixture"
	payment.RecordSettlement(&payment.PaymentRequirements{Network: "eip155:8453", PayTo: "0x2222222222222222222222222222222222222222", Asset: "0x833589fCD6eDb6E08f4c7C32D4f71b54bdA02913", Amount: "10000"}, payment.Receipt{Operation: "weather", Tool: "weather_forecast", Host: "m3o.example", Path: "/api/v1/weather/forecast", Transaction: "0x" + strings.Repeat("a", 64), Payer: "0x" + strings.Repeat("b", 40), DiscoverySource: "agentic.market", DiscoveryVia: "router.example, client.example", DiscoveryMethod: "extension"})
	usage.RecordActivity(usage.Activity{Surface: "x402", PaymentMethod: "x402", Outcome: "challenge", Host: "m3o.example", Tool: "weather_forecast", Price: "0.01 USDC", ReferrerHost: "router.example", DiscoverySource: "agentic.market", DiscoveryVia: "router.example, client.example", DiscoveryMethod: "header"})
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true, Admin: true, Pinned: []string{"docs", "files", "contacts", "news"}})
	defer auth.RemoveAccountForTest(owner)
	for _, spec := range []service.Spec{docs.Spec, files.Spec, contacts.Spec, images.Spec, news.Spec} {
		if _, ok := service.SpecFor(spec.Name); !ok {
			if err := service.Register(spec); err != nil {
				t.Fatal(err)
			}
		}
	}
	// Register the same tool descriptions as runtime startup. In these isolated
	// browser tests the HTTP server is built directly, not through main.
	tool.DeriveTools()
	if len(api.Groups()) == 0 {
		t.Fatal("tool directory fixture is empty")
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
	if _, err := apps.CreateApp(auth.OperatorID, "Unix Time fixture", "layout-utility", "", "utilities", "<p>Time</p>", "", 0, true); err != nil {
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
	// The compact launcher contains deliberate pins, not ownership-based filler.
	for i := 0; i < 10; i++ {
		r := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/apps/layout-app-%d/home", i), strings.NewReader("shortcut=add"))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
		r.Header.Set("X-CSRF-Token", auth.CSRFToken(r))
		w := httptest.NewRecorder()
		apps.Handler(w, r)
		if w.Code != http.StatusSeeOther {
			t.Fatalf("could not pin fixture app: %d", w.Code)
		}
	}
	var eventSourceThread string
	for i, subject := range []string{"Your morning brief", "Train tickets for Saturday", "School trip confirmation"} {
		th := thread.OpenAt(owner, "mail", fmt.Sprintf("ui-mail-%d", i), time.Now().Add(-time.Duration(i+1)*time.Hour))
		thread.Name(owner, th.ID, subject)
		thread.Add(thread.Message{Account: owner, Thread: th.ID, From: "alex@example.test", Role: thread.RolePerson, Text: "Here are the details for your upcoming plans. Everything is ready for you to review."})
		if subject == "School trip confirmation" {
			eventSourceThread = th.ID
		}
	}
	request, err := userdb.Create(apps.StudioRequestsNamespace, owner, "posts", map[string]interface{}{"title": "Shared recipe planner", "body": "Plan family meals together."}, true)
	if err != nil {
		t.Fatal(err)
	}
	workflow, err := agent.SaveWorkflow(owner, agent.Workflow{Name: "UI brief", Description: "Summarise supplied material", Example: "My notes", Steps: []agent.WorkflowStep{{Agent: "micro-text", Instruction: "Summarise"}}})
	if err != nil {
		t.Fatal(err)
	}
	workflowRoute := "/studio?view=workflows&workflow=" + url.QueryEscape(workflow.Ref)
	chat := thread.Open(owner, thread.WebClient, "ui-chat")
	thread.Name(owner, chat.ID, "Planning Saturday")
	thread.Add(thread.Message{Account: owner, Thread: chat.ID, Role: thread.RolePerson, Text: "Help me plan a day out by train."})
	thread.Add(thread.Message{Account: owner, Thread: chat.ID, Role: thread.RoleAgent, Text: "Which town would you like to visit, and what time do you need to be home?"})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
		w, done := app.TimeRequest(w, r)
		defer done()
		switch r.URL.Path {
		case "/admin/users":
			admin.UsersHandler(w, r)
		case "/search":
			search.Handler(w, r)
		case "/admin/x402":
			admin.X402Handler(w, r)
		case "/admin/config":
			admin.ConfigHandler(w, r)
		case "/admin/log":
			admin.LogHandler(w, r)
		case "/admin/activity":
			admin.ErrorsHandler(w, r)
		case "/admin/traffic":
			admin.TrafficHandler(w, r)
		case "/session":
			host402.SessionHandler(w, api.CredentialRequest(r))
		case "/work":
			work.Handler(w, r)
		case "/tasks":
			work.TasksHandler(w, r)
		case "/studio":
			studio.Handler(w, r)
		case "/@" + owner:
			inbox.PersonHandler(w, r)
		case "/home":
			home.Handler(w, r)
		case "/apps":
			home.AppPage(w, r)
		case "/agents":
			agent.RosterHandler(w, r)
		case "/chats", "/chats/new":
			agent.ChatsHandler(w, r)
		case "/services":
			api.ToolsPageHandler(w, r)
		case "/account":
			account.Account(w, r)
		case "/account/clients":
			account.ClientsHandler(w, r)
		case "/account/tokens":
			account.TokenHandler(w, r)
		case "/api":
			publicReferenceHandler(w, r)
		case "/tools":
			api.ServiceToolsPageHandler(w, r)
		case "/about":
			site.AboutHandler(w, r)
		case "/docs":
			docs.Handler(w, r)
		case "/files":
			files.Handler(w, r)
		case "/inbox":
			inboxPageHandler(w, r)
		case "/mail":
			mail.Handler(w, r)
		case "/events":
			eventsPageHandler(w, r)
		case "/agent", "/agent/micro":
			if r.Method == http.MethodPost {
				// A deterministic accepted request: no provider or payment call
				// is needed to exercise browser navigation and recovery.
				var req struct {
					Prompt    string
					ContextID string `json:"context_id"`
					MessageID string `json:"message_id"`
				}
				if json.NewDecoder(r.Body).Decode(&req) != nil || req.Prompt == "" || req.ContextID != thread.Root(owner).ID || req.MessageID == "" {
					http.Error(w, "Expected the Home root conversation", http.StatusBadRequest)
					return
				}
				t := thread.Root(owner)
				thread.Name(owner, t.ID, req.Prompt)
				thread.Add(thread.Message{Account: owner, Thread: t.ID, Role: thread.RolePerson, Text: req.Prompt})
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusAccepted)
				json.NewEncoder(w).Encode(map[string]string{"thread": t.ID, "title": req.Prompt})
			} else {
				agent.ConsoleHandler(w, r)
			}
		case "/agent/pending":
			q := r.URL.Query()
			q.Del("message")
			r.URL.RawQuery = q.Encode()
			agent.PendingHandler(w, r)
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
	widths := []int64{320, 390, 768, 1440}
	budget := 60 * time.Second
	if os.Getenv("UI_LAYOUT_AUDIT") == "1" {
		widths = []int64{320, 390, 700, 701, 760, 761, 768, 800, 801, 1024, 1440}
		budget = 4 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	// Exercise the voice shortcut without accessing audio or a speech provider.
	if err := chromedp.Run(ctx, chromedp.ActionFunc(func(ctx context.Context) error {
		_, err := page.AddScriptToEvaluateOnNewDocument(`
 if(location.pathname==='/home'||location.search==='?view=root'){
 window.SpeechRecognition=class {
 start(){window.micStarted=true}
 stop(){window.micStopped=true;this.onend()}
 };
 window.confirm=()=>{window.micConsent=true;return true};
 }`).Do(ctx)
		return err
	})); err != nil {
		t.Fatal(err)
	}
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
	for _, width := range widths {
		var referenceWidth int
		for _, route := range []string{"/@" + owner, "/apps", "/apps?view=mine", "/apps/new", "/home", "/home?view=apps", "/home?view=library", "/studio?type=agents", "/studio?type=workflows", "/work", "/work?view=scheduled", "/studio?view=templates", "/work?view=history", "/tasks", "/work?view=new", "/tasks?new=1", "/home?view=kids", "/studio", "/studio?view=new-app", "/studio?view=builds", "/studio?view=sales", "/studio?view=payments", "/studio?view=agents", "/studio?view=workflows", "/studio?view=workflows&mode=new", "/studio?view=workflows&mode=updates&new=1", workflowRoute, workflowRoute + "&mode=edit", "/studio?view=requests", "/studio?view=requests&request=" + request.ID, build.URL, "/home?view=feed&edit=1", "/account", "/account/clients", "/account/tokens", "/api", "/tools", "/about", "/services", "/agents", "/inbox", "/inbox?view=chats", "/chats", "/chats/new", "/inbox?view=junk", "/inbox?id=" + eventSourceThread, "/mail", "/mail?view=settings", "/events?view=settings", "/docs", "/files", "/agent/micro?new=1", "/admin/users", "/search", "/admin/x402", "/admin/config#x402", "/admin/log?tab=x402", "/admin/activity?surface=x402", "/admin/traffic"} {
			if err := chromedp.Run(ctx, emulation.SetDeviceMetricsOverride(width, 900, 1, width < 600), chromedp.Navigate(srv.URL+route), chromedp.WaitVisible("main", chromedp.ByQuery)); err != nil {
				t.Fatal(err)
			}
			check := func() {
				t.Helper()
				var valid bool
				if err := chromedp.Run(ctx, chromedp.Evaluate(fmt.Sprintf(`(()=>{const n=document.querySelector('.runtime-navigation').getBoundingClientRect();return ![...document.querySelectorAll('header a, nav a, footer a')].some(a=>a.hostname==='heymicro.org'||a.hostname.endsWith('.heymicro.org'))&&innerWidth===%d&&document.documentElement.scrollWidth<=%d+1&&n.left>=0&&n.right<=%d+1&&n.top>=0&&n.bottom<=900+1})()`, width, width, width), &valid)); err != nil {
					t.Fatal(err)
				}
				if !valid {
					t.Fatalf("%s at %dpx: unexpected product website link, viewport expansion or offscreen navigation", route, width)
				}
			}
			check()
			if route == "/admin/users" || route == "/search" {
				var fits bool
				if err := chromedp.Run(ctx, chromedp.Evaluate(`(()=>{const form=document.querySelector('.filtered-search');if(!form)return false;const bar=form.querySelector('.search-bar'),input=bar.querySelector('input[type=search]');return input.clientWidth>=140 && !bar.querySelector('select') && !!form.querySelector('select') && bar.scrollWidth<=bar.clientWidth+1})()`, &fits)); err != nil || !fits {
					t.Fatalf("search layout %s at %d: %v", route, width, err)
				}
				if route == "/admin/users" {
					if err := chromedp.Run(ctx, chromedp.Click("[data-user-record] summary", chromedp.ByQuery), chromedp.WaitVisible(".user-credit", chromedp.ByQuery)); err != nil {
						t.Fatal(err)
					}
					check()
				}
			}
			if route == "/account/clients" || route == "/account/tokens" || route == "/api" || route == "/tools" || route == "/about" {
				var frame struct {
					Width int
					Valid bool
				}
				if err := chromedp.Run(ctx, chromedp.Evaluate(`(() => {
					const main = document.querySelector('main'), title=main.querySelector('h1'), footer=document.querySelector('footer');
					// A tools directory intentionally uses the shared directory-row card instead
					// of nesting collection links inside informational record cards.
					const content = location.pathname === '/tools'
						? main.querySelector('.tool-group .directory-list a.directory-row[href^="/tools/"]') &&
						  main.querySelector('form.search-bar[action="/tools"] input[name="q"]') &&
						  main.querySelector('form.search-bar[action="/tools"] select[name="service"]')
						: main.querySelector('.section-card,.record-card');
					return {Width: main.offsetWidth, Valid: document.body.classList.contains('public-page') &&
						!!title && main.querySelectorAll('h1').length === 1 &&
						Math.abs(title.getBoundingClientRect().left-main.getBoundingClientRect().left-parseFloat(getComputedStyle(main).paddingLeft)) < 2 &&
						!!content &&
						!!footer && [...document.querySelectorAll('footer a')].map(a=>a.getAttribute('href')).join(' ')==='/about /pricing /developers /privacy /status'};
				})()`, &frame)); err != nil || !frame.Valid {
					t.Fatalf("reference shell on %s at %dpx: %+v (%v)", route, width, frame, err)
				}
				if referenceWidth == 0 {
					referenceWidth = frame.Width
				}
				if frame.Width != referenceWidth {
					t.Fatalf("reference width on %s at %dpx: %d != %d", route, width, frame.Width, referenceWidth)
				}
			}
			if route == "/home" || route == "/apps" || route == "/inbox" || route == "/studio" {
				var consistent bool
				if err := chromedp.Run(ctx, chromedp.Evaluate(`(()=>{const tabs=document.querySelector('main .view-tabs'), active=tabs?.querySelector('[aria-current="page"]'); if(!active)return false;const style=getComputedStyle(active);return getComputedStyle(document.body).backgroundColor==='rgb(255, 255, 255)' && style.borderBottomWidth==='2px' && style.borderBottomColor==='rgb(23, 23, 23)' && style.backgroundColor==='rgba(0, 0, 0, 0)' && !tabs.querySelector('.btn,button')})()`, &consistent)); err != nil || !consistent {
					t.Fatalf("shared neutral tabs on %s at %dpx: %v", route, width, err)
				}
			}
			if route == "/home" {
				var compact bool
				if err := chromedp.Run(ctx, chromedp.Evaluate(`(() => {
					const searchEl=document.querySelector('.home-links a[href="/search"]');
					const chatsEl=document.querySelector('.home-links a[href="/inbox?view=chats"]');
					const inputEl=document.querySelector('[data-home-prompt] .composer, [data-home-prompt] .ask-home-trigger');
					if(!searchEl || !chatsEl || !inputEl) return false;
					const message=document.querySelector('.home-presence').getBoundingClientRect(), date=document.querySelector('.home-date').getBoundingClientRect();
					const card=document.querySelector('[data-home-prompt].section-card').getBoundingClientRect(), field=inputEl.getBoundingClientRect();
					if(card.top-date.bottom>14 || message.top<card.top || message.bottom>field.top || field.left<=card.left || Math.abs(message.left-field.left)>1 || Math.abs((field.left-card.left)-(card.right-field.right))>1 || getComputedStyle(searchEl).textDecorationLine!=='none')return false;
					const search=searchEl.getBoundingClientRect(), chats=chatsEl.getBoundingClientRect(), input=inputEl.getBoundingClientRect();
					const gap=search.top-input.bottom;
					return Math.abs(chats.top-search.top)<2 && gap>=4 && gap<=24 && input.width>0 && input.height>0 && input.left>=0 && input.right<=innerWidth;
				})()`, &compact)); err != nil || !compact {
					t.Fatalf("Home links and Ask Micro control must stay together on %s at %dpx: %v", route, width, err)
				}
			}
			if route == "/home" {
				var valid bool
				if err := chromedp.Run(ctx, chromedp.Click("#command-input", chromedp.ByQuery), chromedp.Evaluate(`(()=>{
 const input=document.querySelector('#command-input'),update=document.querySelector('[data-ask-update]'),panel=document.querySelector('[data-ask-panel]');
 if(document.activeElement!==input||panel.open||panel.querySelector('iframe').hasAttribute('src')||!document.querySelector('#page-title').offsetHeight)return false;
 update.click();if(input.value!==update.dataset.askUpdate)return false;
 input.value='My draft';update.click();if(input.value!=='My draft')return false;
 input.value='';input.dispatchEvent(new Event('input',{bubbles:true}));
 const mic=document.querySelector('[data-home-prompt] .dictation-button');
 if(!mic||window.micStarted)return false;
 mic.click();mic.click();
 return !panel.open&&window.micConsent&&window.micStarted&&window.micStopped;
 })()`, &valid)); err != nil || !valid {
					t.Fatalf("Home inline focus, update or dictation at %dpx: %v", width, err)
				}
			}
			if route == "/agents" {
				var direct bool
				if err := chromedp.Run(ctx, chromedp.Evaluate(`(()=>{
					const links=[...document.querySelectorAll('main .directory-row a[href^="/agent/connect?"]')];
					return links.length>0 && links.every(a=>{
						const r=a.getBoundingClientRect();
						return !a.closest('details') && r.width>0 && r.left>=0 && r.right<=innerWidth;
					});
				})()`, &direct)); err != nil || !direct {
					t.Fatalf("Connect must be a visible link at %dpx: %v", width, err)
				}
				if width <= 700 {
					var compact bool
					if err := chromedp.Run(ctx, chromedp.Evaluate(`(()=>{
						const action=document.querySelector('main .btn-primary');
						if (!action) return false;
						const rect=action.getBoundingClientRect(), style=getComputedStyle(action);
						const face=rect.height-parseFloat(style.borderTopWidth)-parseFloat(style.borderBottomWidth);
						return rect.height>=44 && face===34 && style.backgroundClip==='padding-box' &&
							document.elementFromPoint(rect.left+rect.width/2,rect.top+1)===action;
					})()`, &compact)); err != nil || !compact {
						t.Fatalf("expected compact primary action with a full tap target at %dpx: %v", width, err)
					}
				}
				var ok bool
				if err := chromedp.Run(ctx, chromedp.Evaluate(`!document.querySelector('main a[href="/inbox?view=chats"]') && !document.querySelector('main nav.view-tabs') && !!document.querySelector('main input[name=q]')`, &ok)); err != nil || !ok {
					t.Fatalf("Agents should show a searchable directory without cross-page tabs at %dpx", width)
				}
			}
			if route == "/admin/x402" || route == "/admin/config#x402" {
				var ok bool
				expr := `document.querySelector('main').textContent.includes('agentic.market (reported)') && !!document.querySelector('a[href="/admin/config#x402"]')`
				if route == "/admin/config#x402" {
					expr = `!!document.querySelector('#x402 #X402_NETWORK') && !!document.querySelector('#x402 #X402_HOST') && document.querySelectorAll('#X402_NETWORK').length === 1`
				}
				if err := chromedp.Run(ctx, chromedp.Evaluate(expr, &ok)); err != nil || !ok {
					t.Fatalf("x402 admin content missing at %dpx: %v", width, err)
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
			if route == build.URL || route == "/studio" || route == "/studio?view=builds" {
				var valid bool
				if err := chromedp.Run(ctx, chromedp.Evaluate(`getComputedStyle(document.body).backgroundColor === 'rgb(255, 255, 255)' && getComputedStyle(document.querySelector('.record-card')).backgroundColor === 'rgb(255, 255, 255)' &&
					(location.pathname === '/studio' && !location.search ||
					!!document.querySelector('.studio-updates a[href="/inbox"]') && !!document.querySelector('#push-go') && [...document.querySelectorAll('.studio-updates button, .studio-updates a[href="/account#notifications"]')].some(el=>el.offsetWidth>0))`, &valid)); err != nil || !valid {
					t.Fatalf("Studio canvas or build updates missing on %s: %v", route, err)
				}
			}
			if route == "/inbox" || route == "/inbox?view=junk" {
				var ok bool
				expr := `(()=>{const main=document.querySelector('main'),form=main.querySelector('form.search-bar');return !!form && form.method==='post' && !!form.querySelector('input[name=q]') && ['/inbox/new',location.search==='?view=junk'?'/mail?view=settings':'/mail'].every(x=>main.querySelector('a[href="'+x+'"]')) && !main.querySelector('a[href="/chats/new"]') && (location.search!=='?view=junk'||form.getAttribute('action')==='/inbox?view=junk')})()`
				if err := chromedp.Run(ctx, chromedp.Evaluate(expr, &ok)); err != nil || !ok {
					t.Fatalf("Inbox controls missing on %s at %dpx: %v", route, width, err)
				}
			}
			if route == "/inbox?id="+eventSourceThread {
				if err := chromedp.Run(ctx,
					chromedp.WaitVisible(`main a[href^="/events?new=1&source="]`, chromedp.ByQuery),
					chromedp.Click(`main a[href^="/events?new=1&source="]`, chromedp.ByQuery),
					chromedp.WaitVisible(`main form.record-editor input[name="whenlocal"]`, chromedp.ByQuery),
				); err != nil {
					t.Fatalf("Inbox event handoff failed at %dpx: %v", width, err)
				}
				var ok bool
				if err := chromedp.Run(ctx, chromedp.Evaluate(`(()=>{const main=document.querySelector('main'),title=main.querySelector('input[name=title]'),source=main.querySelector('form.record-editor a[href^="/inbox?id="]');return title?.value==='School trip confirmation' && source?.textContent==='View source' && !main.querySelector('input[name=whenlocal]').value && document.documentElement.scrollWidth<=innerWidth+1})()`, &ok)); err != nil || !ok {
					t.Fatalf("Inbox event draft incomplete at %dpx: %t (%v)", width, ok, err)
				}
			}
			if route == "/studio" || route == "/studio?view=new-app" || route == "/studio?view=apps" || route == "/studio?view=builds" || route == "/studio?view=payments" || strings.HasPrefix(route, "/studio?view=sales") {
				var ok bool
				expr := `(()=>{const main=document.querySelector('main');return [...main.querySelectorAll('nav[aria-label="Studio views"] a')].map(a=>a.textContent).join(' ')==='Projects Review Catalogue' && !!main.querySelector('nav[aria-label="Studio views"] a[href="/studio"][aria-current="page"]') && (['?view=sales','?view=payments'].includes(location.search)?[...main.querySelectorAll('nav[aria-label="Publish settings"] a')].map(a=>a.textContent).join('|')==='Settings|Payments' && main.textContent.includes('Sales and payouts')===location.search.includes('view=payments'):(location.search===''?['?view=sales','?type=agents','?type=workflows'].every(q=>main.querySelector('details a[href="/studio'+q+'"]')):!!main.querySelector('a[href="/studio"]')))})()`
				if err := chromedp.Run(ctx, chromedp.Evaluate(expr, &ok)); err != nil || !ok {
					t.Fatalf("Studio app management on %s at %dpx: %v", route, width, err)
				}
			}
			if route == "/studio?view=workflows&mode=updates&new=1" {
				var ok bool
				if err := chromedp.Run(ctx, chromedp.Evaluate(`!!document.querySelector('main nav[aria-label="Work views"] a[href="/work?view=scheduled"][aria-current="page"]') && !!document.querySelector('main form[action="/work"] [name=when]:enabled')`, &ok)); err != nil || !ok {
					t.Fatalf("Updates must open in Work at %dpx", width)
				}
			}
			if route == "/studio?view=workflows&mode=new" || route == workflowRoute || route == workflowRoute+"&mode=edit" {
				var ok bool
				expr := `!!document.querySelector('main nav[aria-label="Studio views"] a[href="/studio"][aria-current="page"]') && `
				if route == workflowRoute {
					expr += `!!document.querySelector('main textarea[name=input]') && !!document.querySelector('main button[value=run]') && !!document.querySelector('main button[value=schedule]')`
				} else {
					expr += `!!document.querySelector('main .editor-page nav[aria-label=Back] a[href="/studio?view=workflows"]') && document.querySelectorAll('main .editor-page form.record-editor textarea').length===1 && !!document.querySelector('main .editor-page textarea[name=document]')`
				}
				if err := chromedp.Run(ctx, chromedp.Evaluate(expr, &ok)); err != nil || !ok {
					t.Fatalf("Workflow controls on %s at %dpx: %v", route, width, err)
				}
			}
			if route == "/studio?view=agents" || route == "/studio?view=workflows" {
				var ok bool
				expr := `!!document.querySelector('main nav[aria-label="Studio views"] a[aria-current="page"][href="/studio"]') && `
				if route == "/studio?view=agents" {
					expr += `document.querySelector('main').textContent.includes('My agents') && !!document.querySelector('main .card-grid') && !!document.querySelector('main a[href="/studio?view=agents&new=1"]') && !document.querySelector('main form[name=services], main input[name=services]')`
				} else {
					expr += `!!document.querySelector('main a[href="/work?view=scheduled"]') && !!document.querySelector('main a[href="/studio?view=templates"]')`
				}
				if err := chromedp.Run(ctx, chromedp.Evaluate(expr, &ok)); err != nil || !ok {
					t.Fatalf("Studio composer %s at %dpx: %v", route, width, err)
				}
			}
			if strings.HasPrefix(route, "/studio?view=requests") {
				var ok bool
				if err := chromedp.Run(ctx, chromedp.Evaluate(`(()=>{const main=document.querySelector('main');return !main.querySelector('iframe') && main.textContent.includes('Shared recipe planner') && !!main.querySelector(location.search.includes('&request=')?'textarea[name=body]':'input[name=title]') && !!main.querySelector('a[href="/studio"][aria-current="page"]')})()`, &ok)); err != nil || !ok {
					t.Fatalf("Native Studio Requests at %dpx: %v", width, err)
				}
			}
			if title, ok := map[string]string{"/home": "Home", "/home?view=kids": "Kids", "/home?view=feed&edit=1": "Edit feed"}[route]; ok {
				var visible bool
				expr := fmt.Sprintf(`(()=>{const h=document.querySelector('#page-title');return !!h && h.offsetWidth>0 && h.offsetHeight>0 && h.textContent===%q})()`, title)
				if err := chromedp.Run(ctx, chromedp.Evaluate(expr, &visible)); err != nil || !visible {
					t.Fatalf("missing page title %q at %s (%dpx): %v", title, route, width, err)
				}
			}
			if route == "/work?view=new" {
				var ok bool
				if err := chromedp.Run(ctx, chromedp.Evaluate(`(()=>{const s=document.querySelector('main select[name=agent]');const f=s.form,t=f.elements.timing,w=f.elements.when;
 if(!w.disabled || t.value!=='now')return false;
 const pick=(el,value)=>{el.value=value;el.dispatchEvent(new Event('change',{bubbles:true}))};
 pick(t,'later');if(w.disabled || !w.offsetWidth || !f.elements.title.required || !s.querySelector('option[value=me]').disabled)return false;
 pick(t,'now');pick(s,'me');if(!w.disabled || !t.options[1].disabled)return false;
 pick(s,'');return s?.selectedOptions[0]?.textContent==='Micro' && !!s.querySelector('option[value=me]') && !document.querySelector('main a[href="/tasks?new=1"]')})()`, &ok)); err != nil || !ok {
					t.Fatalf("Work assignment at %dpx: %v", width, err)
				}
			}
			if route == "/work" || route == "/tasks" || route == "/work?view=history" {
				var correct bool
				if err := chromedp.Run(ctx, chromedp.Evaluate(`document.querySelector('nav[aria-label="Work views"] [aria-current]').textContent===(location.search.includes('history')?'History':'Tasks') && !!document.querySelector('.runtime-navigation a[href="/work"][aria-current]')`, &correct)); err != nil || !correct {
					t.Fatalf("Work navigation %s: %v", route, err)
				}
			}
			if route == "/inbox" {
				var correct bool
				if err := chromedp.Run(ctx, chromedp.Evaluate(`(()=>{const box=document.querySelector('.bulk-read input[name=id]'),buttons=document.querySelector('.selection-actions');if(!box||!buttons||buttons.offsetHeight)return false;box.click();const visible=buttons.offsetHeight>0;box.click();return visible&&!buttons.offsetHeight})()`, &correct)); err != nil || !correct {
					t.Fatalf("Inbox selection: %v", err)
				}
				if err := chromedp.Run(ctx, chromedp.Evaluate(`[...document.querySelectorAll('main .page-controls .action-menu')].every(d=>{d.open=true;const r=d.querySelector('.action-menu-items').getBoundingClientRect();d.open=false;return r.left>=0&&r.right<=innerWidth&&r.width>0})`, &correct)); err != nil || !correct {
					t.Fatalf("Inbox menus at %d: %v", width, err)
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
					const icons = [...document.querySelectorAll('.runtime-navigation > a > svg, .runtime-navigation > details > summary > svg')].filter(icon => icon.closest("a,summary").getClientRects().length);
					if (icons.length !== (innerWidth<=700?5:7) || icons.some(icon => getComputedStyle(icon).color !== getComputedStyle(icon.closest("a,summary")).color)) return false;
					const apps = document.querySelector('#home-apps');
					if (apps) {
						{
							const grid = document.querySelector('[data-home-library]');
							const card = grid.querySelector('.home-launcher-main > #home-services.section-card');
							if(!card?.querySelector('h4 a[href="/services"]'))return false;
							const row = card.querySelector('.service-shortcuts');
							if (!row || row.children.length!==4 || row.querySelector('a[href="/services"]') || row.clientWidth > grid.clientWidth + 1) return false;
							const icons=[...apps.querySelectorAll('.launcher-tile img')];
                            if([...row.querySelectorAll('.service-icon')].some((icon,i)=>Math.abs(icon.getBoundingClientRect().left-icons[i].getBoundingClientRect().left)>2))return false;
                            const rects=[...row.children].map(a=>a.getBoundingClientRect()),bounds=row.getBoundingClientRect();
							for(const top of new Set(rects.map(r=>r.top))){
								const links=rects.filter(r=>r.top===top);
								if(Math.abs(links[0].left-bounds.left)>2)return false;
							}
							if (innerWidth>760 && row.children.length*86<=row.clientWidth && new Set([...row.children].map(link => link.offsetTop)).size !== 1) return false;
							const sections=[...grid.querySelectorAll('.section-card')].filter(el=>el!==card && el.offsetWidth);
							if (card.getBoundingClientRect().top < apps.getBoundingClientRect().bottom-1) return false;
							if(document.querySelector('.home-sender') || document.querySelector('.view-tabs [aria-current]').textContent.trim()!=='Overview')return false;
							if(innerWidth<=760){
								const ids=['home-events-card','home-recent','home-inbox-preview','home-apps'];
								const positions=sections.sort((a,b)=>ids.indexOf(a.id)-ids.indexOf(b.id)).map(el=>el.getBoundingClientRect().top);
								if(positions.some((top,i)=>i>0 && top<=positions[i-1]))return false;
							}
						}
						const upcoming = document.querySelector('#home-events-card');
						const visibleApps = [...apps.querySelectorAll('.launcher-tile')].filter(tile => tile.getClientRects().length);
						const columns=getComputedStyle(apps.querySelector('.launcher-grid')).gridTemplateColumns.split(' ').length;
						return (innerWidth !== 390 || columns === 4) && visibleApps.length === 10 && visibleApps.every(tile=>tile.hasAttribute('data-home-saved-app')) && !apps.querySelector('.launcher-grid [data-home-app="layout-app-10"]') && apps.querySelector('h4 a[href="/apps"]').textContent==='Apps' &&
							!!upcoming?.querySelector('h4 a[href="/events"]') &&
							!upcoming.querySelector('a[href="/events?view=settings"]') &&
							!apps.querySelector('.section-more') && !apps.querySelector('.section-link');
					}
					const directory = [...document.querySelectorAll('.directory-card .service-icon')];
					const labels = [...document.querySelectorAll('.service-directory > .directory-row .directory-heading')].map(el=>el.textContent.toLowerCase());
					return labels.length === directory.length && labels.every((name,i)=>!i || labels[i-1]<=name) && directory.length >= 5 &&
						new Set(directory.map(icon => getComputedStyle(icon).backgroundColor)).size === 1 && getComputedStyle(directory[0]).backgroundColor === 'rgb(245, 245, 245)';
				})()`
				if err := chromedp.Run(ctx, chromedp.Evaluate(expression, &verified)); err != nil || !verified {
					t.Fatalf("%s at %dpx: icon colors or card links differ from expected (%v)", route, width, err)
				}
			}
			if route == "/apps?view=mine" || route == "/apps/new" {
				var consistent bool
				expr := `!!document.querySelector('main nav[aria-label="App views"] a[href="/apps?view=mine"][aria-current="page"]') && !!document.querySelector('main a[href="/studio?view=new-app"]') && document.querySelectorAll('main .app-directory-card img.directory-icon').length===11 && !document.querySelector('main a[href="/apps/layout-kids-drawing"]') && !document.querySelector('main a[href="/apps/-/catalog"]')`
				if route == "/apps/new" {
					expr = `!!document.querySelector('main a[href="/apps?view=mine"]') && !!document.querySelector('main #new-app-code') && !document.querySelector('main a[href^="/studio"]')`
				}
				if err := chromedp.Run(ctx, chromedp.Evaluate(expr, &consistent)); err != nil || !consistent {
					t.Fatalf("Apps ownership on %s at %dpx: %v", route, width, err)
				}
			}
			if route == "/apps" {
				if err := chromedp.Run(ctx, chromedp.WaitVisible(`main nav[aria-label="App views"] a[href="/apps"][aria-current="page"]`, chromedp.ByQuery)); err != nil {
					t.Fatal(err)
				}
				if err := chromedp.Run(ctx, chromedp.Click(".app-directory-card .action-menu summary", chromedp.ByQuery), chromedp.WaitVisible(".app-directory-card .action-menu-items", chromedp.ByQuery)); err != nil {
					t.Fatal(err)
				}
				check()
				capture(fmt.Sprintf("workspace-%d-app-actions", width))
				var contained bool
				if err := chromedp.Run(ctx, chromedp.Evaluate(`(()=>{const r=document.querySelector('.app-directory-card .action-menu[open] .action-menu-items').getBoundingClientRect();return r.left>=0&&r.right<=innerWidth&&!document.querySelector('.app-directory-card .action-menu .action-menu')})()`, &contained)); err != nil {
					t.Fatal(err)
				}
				if !contained {
					t.Fatalf("App action menu escapes screen at %dpx", width)
				}
				// On devices that render the install control, the last action can wrap
				// onto its own row. Keep the right-aligned dropdown on-screen in this case.
				if width == 320 {
					var wrapped bool
					if err := chromedp.Run(ctx, chromedp.Evaluate(`(()=>{
						const menu=document.querySelector('.app-directory-card .action-menu[open]'), row=menu.parentElement;
						const wrap=document.createElement('span');wrap.style.flex='0 0 100%';row.insertBefore(wrap,menu);
						try {const r=menu.querySelector('.action-menu-items').getBoundingClientRect();const trigger=menu.getBoundingClientRect(), first=row.firstElementChild.getBoundingClientRect();return trigger.top>first.top && r.left>=0 && r.right<=innerWidth;}
						finally {wrap.remove();}
					})()`, &wrapped)); err != nil || !wrapped {
						t.Fatalf("Wrapped app action menu escapes screen at %dpx (%v)", width, err)
					}
				}
				if err := chromedp.Run(ctx, chromedp.Click("h1", chromedp.ByQuery), chromedp.WaitVisible(".app-directory-form input[type=search]", chromedp.ByQuery)); err != nil {
					t.Fatal(err)
				}
				// Pin and unpin a public listing without opening it or losing the catalogue.
				const shortcut = `form[data-home-shortcut-form][action="/apps/layout-kids-drawing/home"] button`
				if err := chromedp.Run(ctx,
					chromedp.Evaluate(`document.querySelector('form[action="/apps/layout-kids-drawing/home"] button').scrollIntoView({block:"center",behavior:"instant"})`, nil),
					chromedp.Click(shortcut+`[value="add"]`, chromedp.ByQuery),
					chromedp.WaitVisible(shortcut+`[value="remove"]`, chromedp.ByQuery),
					chromedp.Click(shortcut+`[value="remove"]`, chromedp.ByQuery),
					chromedp.WaitVisible(shortcut+`[value="add"]`, chromedp.ByQuery),
					chromedp.Poll(`location.pathname==='/apps' && document.querySelector('nav[aria-label="App views"] a').textContent==='All apps'`, nil),
				); err != nil {
					t.Fatalf("direct catalogue pin action at %dpx: %v", width, err)
				}
				check()
				var alphabetical bool
				if err := chromedp.Run(ctx, chromedp.Evaluate(`(()=>{const names=[...document.querySelectorAll('.app-directory-card h2')].map(h=>h.textContent.toLowerCase());return names.length>1 && names.every((n,i)=>!i||names[i-1]<=n) && !!document.querySelector('.app-directory-card a[href="/apps/layout-utility"],.app-directory-card a[href="/apps/layout-app-0"]') && !document.querySelector('[data-app-sort],button[name="category"]')})()`, &alphabetical)); err != nil || !alphabetical {
					t.Fatalf("alphabetical apps including utilities at %d: %v", width, err)
				}
				capture(fmt.Sprintf("workspace-%d-apps-all", width))
				if _, err := chromedp.RunResponse(ctx, chromedp.Evaluate(`(() => {
                    const select=document.querySelector('select[name="category"]');
                    select.value="kids";
                    select.dispatchEvent(new Event("change",{bubbles:true}));
                })()`, nil)); err != nil {
					t.Fatal(err)
				}
				var filtered bool
				if err := chromedp.Run(ctx, chromedp.Evaluate(`location.search==="?category=kids" &&
                    document.querySelector('select[name="category"]').value==="kids" &&
                    !!document.querySelector('.app-directory-card a[href="/apps/layout-kids-drawing"]') &&
                    !document.querySelector('.app-directory-card a[href="/apps/layout-app-0"],nav[aria-label="App views"] a[href*="kids"]')`, &filtered)); err != nil || !filtered {
					t.Fatalf("Kids category at %dpx: %v", width, err)
				}
				check()

			}
			if route == "/mail" || route == "/mail?view=settings" {
				var controls bool
				if err := chromedp.Run(ctx, chromedp.Evaluate(`(() => {
					const main = document.querySelector('main');
					if ([...main.querySelectorAll('summary')].some(summary => /Mail (options|settings)/.test(summary.textContent))) return false;
					if (location.search) {
						return !!main.querySelector('nav[aria-label="Mail folders"] a[href="/mail"]') && !!main.querySelector('#gmail') &&
							!!main.querySelector('code') && !!main.querySelector('#allowed-sender');
					}
					return location.pathname==="/mail" && !!main.querySelector('a[href="/mail?compose=true"]') && !!main.querySelector('a[href="/mail?view=settings"]') && !main.querySelector('#allowed-sender');
				})()`, &controls)); err != nil || !controls {
					t.Fatalf("%s at %dpx: unexpected mail settings layout (%v)", route, width, err)
				}
			}
			if route == "/account" {
				var accountLayout bool
				if err := chromedp.Run(ctx, chromedp.Evaluate(`(() => {
					const exportButton = document.querySelector('form[action="/account/export"] button');
					const importForm = document.querySelector('form[action="/account/import"]');
					const importFile = importForm && importForm.querySelector('input[type="file"][name="archive"]');
					const importButton = importForm && importForm.querySelector('button[type="submit"]');
					return [...document.querySelectorAll('.account-group>.card')].every(e=>getComputedStyle(e).boxShadow==='none') &&
						!!exportButton && exportButton.getBoundingClientRect().right <= innerWidth &&
						!!importFile && importFile.getBoundingClientRect().right <= innerWidth &&
						!!importButton && importButton.getBoundingClientRect().right <= innerWidth;
				})()`, &accountLayout)); err != nil {
					t.Fatal(err)
				}
				if !accountLayout {
					t.Fatal("Account settings, data export or data import do not fit the shared layout")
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
		chromedp.Evaluate(`localStorage.removeItem('mu-recent:workspace_ui_fixture')`, nil),
		chromedp.Reload(),
		chromedp.WaitNotVisible("#home-recent [data-home-no-recent]", chromedp.ByQuery),
		chromedp.Evaluate(`localStorage.setItem('mu-recent:workspace_ui_fixture',JSON.stringify([0,1,2,3].map(i=>({kind:'app',title:'App '+i,url:'/apps/layout-app-'+i}))))`, nil),
		chromedp.Reload(),
		chromedp.WaitVisible("#home-recent .recent-row:nth-child(4)", chromedp.ByQuery),
		chromedp.Evaluate(`(() => {
			const cards = ['home-apps','home-recent','home-events-card','home-inbox-preview','home-services'];
			const apps = [...document.querySelectorAll('#home-apps .launcher-tile')];
			const bottoms = cards.map(id => document.getElementById(id).getBoundingClientRect().bottom);
			const tops = apps.map(tile=>tile.getBoundingClientRect().top);
			const left = document.querySelector('.home-launcher-main').getBoundingClientRect();
			const right = document.querySelector('.home-side').getBoundingClientRect();
			return {fits: !document.getElementById('home-notes') && left.width > 0 && (!right.width || left.right <= right.left) && Math.abs(left.top-document.querySelector('#home-recent').getBoundingClientRect().top)<1 && document.querySelector('[data-home-prompt]').getBoundingClientRect().bottom<=document.querySelector('#home-apps').getBoundingClientRect().top && document.documentElement.scrollHeight<=innerHeight && bottoms.every(bottom=>bottom<=innerHeight) && apps.length===10 && new Set(tops).size===2 && document.documentElement.scrollWidth<=innerWidth,bottoms,tops,width:document.documentElement.scrollWidth};
		})()`, &layout),
	); err != nil || !layout.Fits {
		capture("workspace-1280-compact-home")
		t.Fatalf("Home cards should all fit at 1280x720: %+v (%v)", layout, err)
	}
	capture("workspace-1280-compact-home")

	// Submit inline and reopen from another page while pending.
	const ready = `(()=>{const d=document.querySelector('[data-ask-frame]').contentDocument;return d?.readyState==='complete' && !!d.querySelector('#command-form')})()`
	const submit = `(text=>{
		const doc=document.querySelector('[data-ask-panel]').open?document.querySelector('[data-ask-frame]').contentDocument:document;
		const form=doc.querySelector('#command-form'), input=doc.querySelector('#command-input');
		window.accepted=false;
		form.addEventListener('message-accepted',()=>window.accepted=true,{once:true});
		input.value=text;
		input.dispatchEvent(new Event('input'));
		form.requestSubmit();
	})`
	if err := chromedp.Run(ctx,
		emulation.SetDeviceMetricsOverride(390, 900, 1, true),
		chromedp.Navigate(srv.URL+"/home"),
		chromedp.Click("#command-input", chromedp.ByQuery),
		chromedp.Evaluate(submit+`('Inline preview')`, nil),
		chromedp.Poll(`window.accepted===true`, nil),
	); err != nil {
		t.Fatalf("submit Home preview: %v", err)
	}
	for _, row := range thread.List(owner, 0) {
		thread.MarkSeen(owner, row.ID)
	}
	thread.Add(thread.Message{Account: owner, Thread: thread.Root(owner).ID, Role: thread.RoleAgent, Text: "**Inline answer**"})
	if err := chromedp.Run(ctx,
		chromedp.Poll(`document.querySelector('.home-exchange .answer strong')?.textContent==='Inline answer' && !document.querySelector('#send').disabled && !document.querySelector('[data-ask-panel]').open`, nil),
		chromedp.Poll(`!document.querySelector('[data-ask-update]').textContent.includes('unread conversation')`, nil),
		chromedp.Poll(`document.querySelector('#command-input').getBoundingClientRect().top>=document.querySelector('#responses').getBoundingClientRect().bottom && document.querySelector('#command-input').placeholder==='Reply to Micro…'`, nil),
		chromedp.Click("#command-input", chromedp.ByQuery),
		chromedp.Evaluate(submit+`('First quick question')`, nil),
		chromedp.Poll(`window.accepted && !document.querySelector('[data-ask-panel]').open && document.querySelectorAll('#responses .request').length===2 && document.querySelector('#responses .answer strong')?.textContent==='Inline answer' && document.querySelectorAll('#responses .request')[1].textContent.includes('First quick question') && document.querySelector('#command-input').getBoundingClientRect().top>=document.querySelector('#responses').getBoundingClientRect().bottom`, nil),
		chromedp.Click("[data-dismiss-answer]", chromedp.ByQuery),
		chromedp.Poll(`document.querySelector('.home-exchange').offsetHeight===0`, nil),
		chromedp.Navigate(srv.URL+"/apps"),
		chromedp.Click(".ask-trigger", chromedp.ByQuery),
		chromedp.Poll(ready, nil),
		chromedp.Poll(`(()=>{const d=document.querySelector('[data-ask-frame]').contentDocument;return location.pathname==='/apps' && d.querySelector('#responses').textContent.includes('First quick question') && !d.querySelector('#send').disabled})()`, nil),
	); err != nil {
		t.Fatalf("pending conversation lost across pages: %v", err)
	}
	var readable bool
	thread.Add(thread.Message{Account: owner, Thread: thread.Root(owner).ID, Role: thread.RoleAgent, Text: "**First answer**"})
	if err := chromedp.Run(ctx,
		chromedp.Poll(`(()=>{const d=document.querySelector('[data-ask-frame]').contentDocument;return !!d.querySelector('#responses strong') && !d.querySelector('#send').disabled})()`, nil),
		chromedp.Evaluate(`(() => {
			const d=document.querySelector('[data-ask-frame]').contentDocument;
			const style=selector=>d.defaultView.getComputedStyle(d.querySelector(selector));
			const reply=style('.answer .message-body');
			const box=d.querySelector('.composer').getBoundingClientRect();
			const send=d.querySelector('#send').getBoundingClientRect();
			const inset=box.right-send.right;
			const input=d.querySelector('#command-input');
			input.blur();
			const resting=style('.composer').borderColor;
			input.focus();
			const focused=style('.composer').borderColor;
			if(focused===resting || focused!=='rgb(133, 133, 133)' || style('#command-input').boxShadow!=='none') return false;
			return Math.abs(box.left-(d.defaultView.innerHeight-box.bottom))<1 &&
				send.width===send.height && send.width>=44 &&
				Math.abs(box.bottom-send.bottom-inset)<1 && inset===parseFloat(style('.composer').paddingRight)+1 && inset>=5 &&
				reply.fontSize==='16px' && reply.lineHeight==='26px' &&
				style('.request .message-body').fontSize==='16px' &&
				style('.composer textarea').fontSize==='16px' && style('.turn .ib-at').fontSize==='13px';
		})()`, &readable),
		chromedp.Evaluate(submit+`('Second quick question')`, nil),
		chromedp.Poll(`window.accepted===true`, nil),
		chromedp.Click("[data-ask-close]", chromedp.ByQuery),
		chromedp.Poll(`location.pathname==='/apps' && !document.querySelector('[data-ask-panel]').open`, nil),
		chromedp.Navigate(srv.URL+"/home"),
		chromedp.Poll(`!document.querySelector('[data-ask-frame]').hasAttribute('src') && !document.querySelector('#responses').textContent.includes('First quick question')`, nil),
		chromedp.Click(".ask-trigger", chromedp.ByQuery),
		chromedp.Poll(ready, nil),
		chromedp.Poll(`['First quick question','First answer','Second quick question'].every(s=>document.querySelector('[data-ask-frame]').contentDocument.querySelector('#responses').textContent.includes(s))`, nil),
	); err != nil {
		t.Fatalf("Micro dialog lost conversation history: %v", err)
	}
	if !readable {
		t.Fatal("reopened chat must preserve text sizing, equal composer margins and a square send target")
	}

	// A fresh no-model install keeps the same responsive Home shell but does
	// not offer a composer that can only fail. Check the representative phone
	// and desktop widths against the actual rendered state.
	previousReady := app.AgentReady
	app.AgentReady = func() bool { return false }
	defer func() { app.AgentReady = previousReady }()
	for _, width := range []int64{390, 1440} {
		var valid bool
		if err := chromedp.Run(ctx,
			emulation.SetDeviceMetricsOverride(width, 900, 1, width < 600),
			chromedp.Navigate(srv.URL+"/home"),
			chromedp.Click("[data-home-prompt] [data-ask-open]", chromedp.ByQuery),
			chromedp.Poll(`!!document.querySelector('[data-ask-frame]').contentDocument?.querySelector('[data-agent-unavailable]')`, &valid),
			chromedp.Evaluate(`(() => {const panel=document.querySelector('[data-ask-panel]'), doc=panel.querySelector('iframe').contentDocument; return !panel.hidden && !doc.querySelector('#command-form') && document.documentElement.scrollWidth <= innerWidth + 1 && !!doc.querySelector('[data-agent-unavailable] a[href="/admin/config"]')})()`, &valid),
		); err != nil || !valid {
			t.Fatalf("no-model Home state at %dpx: %t (%v)", width, valid, err)
		}
		if err := chromedp.Run(ctx, chromedp.Click("[data-ask-close]", chromedp.ByQuery)); err != nil {
			t.Fatal(err)
		}
	}
}
