package server

import (
	"context"
	"fmt"
	"mu/account"
	"mu/home"
	"mu/internal/site"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/chromedp"
	"mu/agent"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/service"
	"mu/service/apps"
	"mu/service/news"
	"mu/studio"
	"mu/x402"
)

func TestLandingCanvasBrowser(t *testing.T) {
	t.Run("entry", testHomeEntryBrowser)
	t.Setenv("MU_PUBLIC_HOME", "full")
	browser := os.Getenv("CHROME_PATH")
	if testing.Short() || browser == "" {
		t.Skip("browser test requires CHROME_PATH")
	}
	// Production registers Apps, which enables the generic service description.
	if _, ok := service.SpecFor(apps.Spec.Name); !ok {
		if err := service.Register(apps.Spec); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("MU_PUBLIC_DEMO", "true")
	t.Setenv("STRIPE_SECRET_KEY", "test-only")
	t.Setenv("STRIPE_WEBHOOK_SECRET", "test-only")
	const owner = auth.OperatorID
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true})
	defer auth.RemoveAccountForTest(owner)
	if _, err := apps.CreateApp(owner, "Shopping List", "hub-shopping-list", "", "", "<p>Shopping list</p>", "", 0, true); err != nil {
		t.Fatal(err)
	}
	defer apps.DeleteApp("hub-shopping-list")
	for _, name := range []string{"Whiteboard", "PDF Editor", "Kanban", "Meal Planner", "Focus Timer", "Image Resizer", "World Explorer"} {
		if _, err := apps.CreateApp(owner, name, strings.ToLower(strings.ReplaceAll(name, " ", "-")), "", "", "<p>Free app</p>", "", 0, true); err != nil {
			t.Fatal(err)
		}
		defer apps.DeleteApp(strings.ToLower(strings.ReplaceAll(name, " ", "-")))
	}
	if _, err := apps.CreateApp(owner, "Paid fixture", "hub-paid-fixture", "", "", "<p>Paid</p>", "", 5, true); err != nil {
		t.Fatal(err)
	}
	defer apps.DeleteApp("hub-paid-fixture")
	for i := range 20 {
		if _, err := apps.CreateApp(owner, fmt.Sprintf("Test app %02d", i), fmt.Sprintf("hub-test-app-%02d", i), "", "", "<p>Free app</p>", "", 0, true); err != nil {
			t.Fatal(err)
		}
		defer apps.DeleteApp(fmt.Sprintf("hub-test-app-%02d", i))
	}
	auth.SetAccountForTest(&auth.Account{ID: "asim", Approved: true})
	defer auth.RemoveAccountForTest("asim")
	if fixture, err := apps.CreateApp("asim", "Pattern Play", "pattern-play", "", "kids", "<button>Choose a pattern</button>", "", 0, true); err != nil {
		t.Fatal(err)
	} else {
		fixture.Installation = &apps.Installation{Managed: true, Placements: []string{"kids-feature"}}
	}
	defer apps.DeleteApp("pattern-play")
	if _, err := apps.CreateApp("asim", "Draw", "kids-draw", "", "kids", "<p>Draw</p>", "", 0, true); err != nil {
		t.Fatal(err)
	}
	defer apps.DeleteApp("kids-draw")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			if r.URL.Query().Has("hosted-test") {
				r.Host = "micro.mu"
				if r.URL.Query().Has("populated") {
					w.Header().Set("Content-Type", "text/html; charset=utf-8")
					posts := []*news.Post{
						{ID: "story-1", Title: "A new rail timetable brings more frequent local services", URL: "https://rail.example/rail", Category: "UK", PostedAt: time.Now().Add(-time.Hour)},
						{ID: "story-2", Title: "Researchers share new findings on the night sky", URL: "https://science.example/science", Category: "Tech", PostedAt: time.Now().Add(-2 * time.Hour)},
						{ID: "story-3", Title: "Community library opens its doors to readers", URL: "https://library.example/library", Category: "World", PostedAt: time.Now().Add(-3 * time.Hour)},
					}
					preview := home.PublicFeedHTML(posts, `<article class="preview-entry"><h3><a href="/blog/post?id=fixture">A story worth reading</a></h3><p>See what is new in the workspace today.</p></article>`, "", `<p>Market update</p>`, `<article class="preview-entry"><p>A short update from the community.</p></article>`)
					fmt.Fprint(w, app.ConsoleHTML("Micro · Home", preview, nil))
					return
				}
			}
			IndexHandler(w, r)
		case "/news.png", "/video.png", "/maps.svg", "/search.svg", "/markets.svg", "/post.png", "/social.svg", "/islam.svg", "/weather.svg", "/workspace-preview.png", "/feed-preview.png", "/account.png", "/apps.svg":
			http.ServeFile(w, r, "../app/html"+r.URL.Path)
		case "/agents":
			agent.RosterHandler(w, r)
		case "/apps":
			apps.Handler(w, r)
		case "/studio":
			studio.Handler(w, r)
		case "/x402":
			x402.AboutHandler(w, r)
		case "/developers":
			site.DevelopersHandler(w, r)
		case "/about":
			r.Host = "micro.mu"
			site.AboutHandler(w, r)
		case "/pricing":
			r.Host = "micro.mu"
			site.PricingHandler(w, r)
		case "/mu.js":
			w.Header().Set("Content-Type", "text/javascript")
			http.ServeFile(w, r, "../app/html/mu.js")
		case "/mu.css":
			http.ServeFile(w, r, "../app/html/mu.css")
		default:
			if strings.HasPrefix(r.URL.Path, "/apps/") {
				apps.Handler(w, r)
				return
			}
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	opts := append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(browser), chromedp.Flag("no-sandbox", true))
	alloc, stop := chromedp.NewExecAllocator(context.Background(), opts...)
	defer stop()
	browserCtx, closeBrowser := chromedp.NewContext(alloc)
	defer closeBrowser()
	ctx, cancel := context.WithTimeout(browserCtx, 30*time.Second)
	defer cancel()

	// Public navigation must remain distinguishable from the white canvas,
	// including when the current tab changes, without scrolling sideways.
	const publicTabContrast = `(() => {
		const nav = document.querySelector('.public-app-hub > .view-tabs');
		if (!nav) return false;
		const tabs = [...nav.querySelectorAll('a')];
		const active = tabs.filter(a => a.getAttribute('aria-current') === 'page');
        if (innerWidth <= 700) {
            const above = nav.getBoundingClientRect().top - document.querySelector('header').getBoundingClientRect().bottom;
            const gap = tabs[1].getBoundingClientRect().left - tabs[0].getBoundingClientRect().right;
            if (above < 0 || above > 12 || gap < 4 || gap > 12) return false;
        }
		const onStart = location.pathname==='/' || location.pathname==='/apps' || location.pathname==='/studio';
		return tabs.map(a=>a.textContent).join(' ')==='Home Feed Apps Kids Studio' &&
			active.length === (onStart ? 1 : 0) &&
            new Set(tabs.map(a=>a.offsetTop)).size===1 &&
			nav.scrollWidth <= nav.clientWidth + 1 &&
			tabs.every(a => {
				const style = getComputedStyle(a);
				return a === active[0]
					? style.borderBottomColor === 'rgb(23, 23, 23)' && style.color === 'rgb(23, 23, 23)'
					: style.borderBottomColor === 'rgba(0, 0, 0, 0)';
			});
	})()`

	for _, width := range []int64{320, 390, 768, 1440} {
		t.Run(fmt.Sprintf("%dpx", width), func(t *testing.T) {
			// Both ordinary self-hosted and hosted entry points render the same
			// start-page composition. The server policy controls only the prompt.
			if err := chromedp.Run(ctx,
				emulation.SetDeviceMetricsOverride(width, 900, 1, width < 600),
				chromedp.Navigate(server.URL),
				chromedp.WaitVisible("#guest-home-title", chromedp.ByQuery),
				chromedp.Poll(publicTabContrast, nil, chromedp.WithPollingTimeout(3*time.Second)),
				chromedp.Poll(`document.querySelector('#guest-home-title').textContent==='Micro' && !!document.querySelector('#guest-apps .launcher-grid') && !!document.querySelector('#guest-services a[href="/web"]') && !document.querySelector('#guest-weather') && !document.querySelector('.landing-preview') && document.documentElement.scrollWidth<=innerWidth+1`, nil),
			); err != nil {
				t.Fatalf("self-hosted start page at %dpx: %v", width, err)
			}
			if err := chromedp.Run(ctx,
				chromedp.Navigate(server.URL+"/?hosted-test"),
				chromedp.WaitVisible(".public-app-hub", chromedp.ByQuery),
				chromedp.Poll(publicTabContrast, nil, chromedp.WithPollingTimeout(3*time.Second)),
				chromedp.Poll(`(() => {
					const appIcon = document.querySelector('.public-app-hub .launcher-tile img');
					return appIcon?.naturalWidth > 0 &&
						!!document.querySelector('#guest-apps h4 a[href="/apps"]') &&
						!!document.querySelector('header a[href="/login"]') &&
      !document.querySelector('.guest-start a[href="/signup"]') &&
      document.querySelector('header a[href="/signup"]').textContent==='Signup' &&
      document.querySelector('header a[href="/login"]').textContent==='Login' &&
      document.querySelector('footer a[href="/about"]') &&
      ![...document.querySelectorAll('header a, nav a, footer a')].some(a=>a.hostname==='heymicro.org'||a.hostname.endsWith('.heymicro.org')) &&
      document.querySelector('#guest-home-title').textContent==='Micro' &&
      [...document.querySelectorAll('.public-app-hub>.view-tabs a')].map(a=>a.textContent).join(' ')==='Home Feed Apps Kids Studio' &&
						document.documentElement.scrollWidth <= innerWidth &&
						!document.querySelector('header a[href="/pricing"]') && [...document.querySelectorAll('footer a')].map(a=>a.getAttribute('href')).join(' ')==='/about /pricing /developers /privacy /status' &&
						!!document.querySelector('.view-tabs a[href="/?view=studio"]') && !document.querySelector('.view-tabs a[href="/x402"]') &&
						!document.querySelector('footer a[href="/install"]') &&
						!document.querySelector('.home-story');
				})()`, nil),
			); err != nil {
				t.Fatalf("hosted workspace entry: %v", err)
			}
			if err := chromedp.Run(ctx, chromedp.Navigate(server.URL+"/?hosted-test&populated&view=feed"),
				chromedp.WaitVisible("#guest-blog", chromedp.ByQuery),
				chromedp.Poll(`document.querySelector('#guest-blog').innerText.includes('A story worth reading') && document.querySelector('#guest-news a[href="/news"]') && [...document.querySelectorAll('#guest-blog,#guest-news,#guest-social')].map(card=>card.id).join(',')==='guest-blog,guest-news,guest-social' && !document.querySelector('#guest-live') && document.documentElement.scrollWidth<=innerWidth`, nil),
				chromedp.Navigate(server.URL+"/?hosted-test"),
				chromedp.WaitVisible("#guest-live", chromedp.ByQuery)); err != nil {
				t.Fatal(err)
			}
			var guestLayoutOK bool
			if err := chromedp.Run(ctx, chromedp.Evaluate(`(()=>{
 const box=sel=>document.querySelector(sel).getBoundingClientRect();
 const assistant=box('.guest-ask'),apps=box('#guest-apps'),examples=box('#guest-live'),services=box('#guest-services');
 const tiles=[...document.querySelectorAll('#guest-services .service-shortcuts>a')];
 return !document.querySelector('#guest-news,#guest-blog,#guest-today') && /^Good (morning|afternoon|evening), how can I help/.test(document.querySelector('[data-public-greeting]').textContent) &&
 document.querySelector('#guest-recent').nextElementSibling.id==='guest-apps' && document.querySelector('[data-demo-form] textarea').value==='' &&
 Math.abs(box('#guest-apps .launcher-tile img').left-box('#guest-services .service-icon').left)<2 &&
 tiles.length===8 && document.querySelectorAll('#guest-apps .launcher-tile').length===8 && tiles.every(a=>a.querySelector('img').naturalWidth>0) &&
 document.documentElement.scrollWidth<=innerWidth && apps.top>=assistant.bottom && services.top>=apps.bottom &&
 (innerWidth>760?examples.left>=apps.right:examples.top>=apps.bottom&&services.top>=examples.bottom)
 })()`, &guestLayoutOK)); err != nil || !guestLayoutOK {
				t.Fatalf("guest workspace layout at %d: %v", width, err)
			}
			if dir := os.Getenv("UI_SCREENSHOTS"); dir != "" {
				var shot []byte
				if err := chromedp.Run(ctx, chromedp.CaptureScreenshot(&shot)); err != nil {
					t.Fatal(err)
				}
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("guest-start-%d.png", width)), shot, 0600); err != nil {
					t.Fatal(err)
				}
			}

			if err := chromedp.Run(ctx,
				chromedp.Poll(`!!document.querySelector('#guest-live a') && !document.querySelector('[data-sample-approve]')`, nil),
				emulation.SetFocusEmulationEnabled(true),
				chromedp.Focus(".guest-assistant textarea", chromedp.ByQuery),
				chromedp.Poll(`(() => {
					const field = document.querySelector('.guest-assistant textarea');
					const style = getComputedStyle(field);
					return field.matches(':focus') && style.outlineStyle === 'none' && style.boxShadow === 'none' && field.form.matches('.composer:focus-within') && getComputedStyle(field.form).borderColor !== 'rgba(0, 0, 0, 0)';
				})()`, nil, chromedp.WithPollingTimeout(3*time.Second)),
			); err != nil {
				t.Fatalf("guest field focus at %dpx: %v", width, err)
			}
			// Exercise the public composer without contacting a model.
			if err := chromedp.Run(ctx,
				chromedp.Evaluate(`(()=>{
                const field=document.querySelector('[data-demo-form] textarea');
                const fetchOriginal=window.fetch;
                window.fetch=async(url,options)=>{
                  if(url!=='/'||options?.method!=='POST')return fetchOriginal(url,options);
                  const req=JSON.parse(options.body);
                  return Response.json({html:'Reply '+req.history.length,text:'Answer'});
                };
                field.value='First';
                field.dispatchEvent(new KeyboardEvent('keydown',{key:'Enter',shiftKey:true,bubbles:true,cancelable:true}));
                if(!field.value)throw Error('Shift+Enter submitted');
                field.dispatchEvent(new KeyboardEvent('keydown',{key:'Enter',bubbles:true,cancelable:true}));
              })()`, nil),
				chromedp.Poll(`document.querySelector('[data-demo-responses]').textContent.includes('Reply 0')`, nil),
				chromedp.Evaluate(`(()=>{const field=document.querySelector('[data-demo-form] textarea');field.value='Second';field.dispatchEvent(new KeyboardEvent('keydown',{key:'Enter',bubbles:true,cancelable:true}));})()`, nil),
				chromedp.Poll(`(()=>{const turns=document.querySelectorAll('[data-demo-responses] .turn');return turns.length===2&&turns[1].textContent.includes('Reply 2')&&turns[1].getBoundingClientRect().bottom<=document.querySelector('[data-demo-form]').getBoundingClientRect().top+1})()`, nil),
			); err != nil {
				t.Fatalf("public follow-up at %dpx: %v", width, err)
			}
			var homeWidth, walletWidth, appsWidth int
			const hubWidth = `document.querySelector('.public-app-hub').offsetWidth`
			if err := chromedp.Run(ctx,
				chromedp.Evaluate(hubWidth, &homeWidth),
				chromedp.Click(`footer a[href="/about"]`, chromedp.ByQuery),
				chromedp.WaitVisible(`main a[href="/developers"]`, chromedp.ByQuery),
				chromedp.Click(`main a[href="/developers"]`, chromedp.ByQuery),
				chromedp.WaitVisible(`main a[href="/x402"]`, chromedp.ByQuery),
				chromedp.Click(`main a[href="/x402"]`, chromedp.ByQuery),
				chromedp.WaitVisible(`.wallet-guide h1`, chromedp.ByQuery),
				chromedp.Poll(publicTabContrast, nil, chromedp.WithPollingTimeout(3*time.Second)),
				chromedp.Evaluate(hubWidth, &walletWidth),
			); err != nil || walletWidth != homeWidth {
				t.Fatalf("Home %dpx, x402 %dpx: %v", homeWidth, walletWidth, err)
			}
			if err := chromedp.Run(ctx,
				chromedp.Click(`.view-tabs a[href="/?view=apps"]`, chromedp.ByQuery),
				chromedp.WaitVisible(`.view-tabs a[href="/?view=apps"][aria-current="page"]`, chromedp.ByQuery),
				chromedp.Poll(publicTabContrast, nil, chromedp.WithPollingTimeout(3*time.Second)),
				chromedp.Evaluate(hubWidth, &appsWidth),
				chromedp.WaitVisible(`.app-directory-form input[type=search]`, chromedp.ByQuery),
				chromedp.Poll(`!!document.querySelector('main > .public-app-hub:first-child > .view-tabs:first-child + .public-intro h1') && document.querySelectorAll('main h1').length === 1 && document.documentElement.scrollWidth <= innerWidth && document.querySelector('.view-tabs').scrollWidth <= document.querySelector('.view-tabs').clientWidth`, nil, chromedp.WithPollingTimeout(3*time.Second)),
				chromedp.Click(`nav[aria-label="Browse apps"] a[href="/?view=apps&pricing=free"]`, chromedp.ByQuery),
				chromedp.WaitVisible(`nav[aria-label="Browse apps"] a[href$="pricing=free"][aria-current="page"]`, chromedp.ByQuery),
				chromedp.Poll(`!document.querySelector('.app-directory-form a, a[href="/apps/hub-paid-fixture"]')`, nil),
				chromedp.Click(`nav[aria-label="Browse apps"] a[href$="pricing=paid"]`, chromedp.ByQuery),
				chromedp.WaitVisible(`a[href="/apps/hub-paid-fixture"]`, chromedp.ByQuery),
				chromedp.Poll(`!document.querySelector('.app-directory-form a')`, nil),
				chromedp.Click(`nav[aria-label="Browse apps"] a[href="/?view=apps"]`, chromedp.ByQuery),
				chromedp.WaitVisible(`nav[aria-label="Browse apps"] a[href="/?view=apps"][aria-current="page"]`, chromedp.ByQuery),
				chromedp.NavigateBack(),
				chromedp.WaitVisible(`nav[aria-label="Browse apps"] a[href="/?view=apps&pricing=paid"]`, chromedp.ByQuery),
				chromedp.Navigate(server.URL+"/agents"),
				chromedp.Poll(publicTabContrast, nil, chromedp.WithPollingTimeout(3*time.Second)),
				chromedp.WaitVisible(`#guest-agents-title`, chromedp.ByQuery),
				chromedp.Poll(`document.querySelectorAll('main h1').length === 1 &&
                  document.querySelectorAll('.guest-discover > .record-card').length === 3 &&
                  !!document.querySelector('.guest-welcome a[href="/signup?redirect=%2Fagents"]') &&
                  document.documentElement.scrollWidth <= innerWidth`, nil, chromedp.WithPollingTimeout(3*time.Second)),
				chromedp.Click(`.view-tabs a[href="/?view=studio"]`, chromedp.ByQuery),
				chromedp.WaitVisible("#guest-studio-title", chromedp.ByQuery),
				chromedp.Poll(publicTabContrast, nil, chromedp.WithPollingTimeout(3*time.Second)),
				chromedp.Click(`.studio-rhyme input[value="3"]`, chromedp.ByQuery),
				chromedp.WaitVisible(`.studio-rhyme [aria-live] span:last-child`, chromedp.ByQuery),
				chromedp.Poll(`(() => {
                    const intro = document.querySelector('.public-intro');
                    const cards = document.querySelectorAll('.guest-discover > .record-card');
                    const grid = document.querySelector('.guest-discover');
                    const examples = document.querySelector('#studio-examples')?.closest('section');
                    return grid && examples &&
                        examples.getBoundingClientRect().top - grid.getBoundingClientRect().bottom === parseFloat(getComputedStyle(grid).rowGap) &&
                        !!intro?.querySelector('#guest-studio-title') && cards.length === 3 &&
                        intro.getBoundingClientRect().bottom < cards[0].getBoundingClientRect().top;
                })()`, nil),
				chromedp.Poll(`!!document.querySelector('.public-app-hub > .view-tabs a[href="/?view=studio"][aria-current="page"]')`, nil),
				chromedp.Poll(`getComputedStyle(document.body).backgroundColor === 'rgb(255, 255, 255)' && getComputedStyle(document.querySelector('.record-card')).backgroundColor === 'rgb(255, 255, 255)' && document.documentElement.scrollWidth <= innerWidth`, nil),
				chromedp.Click(`footer a[href="/about"]`, chromedp.ByQuery),
				chromedp.WaitVisible(`main a[href="/install"]`, chromedp.ByQuery),
				chromedp.WaitVisible(`main a[href="/developers"]`, chromedp.ByQuery),
				chromedp.WaitVisible(`main a[href="/pricing"]`, chromedp.ByQuery),
				chromedp.Click(`main a[href="/pricing"]`, chromedp.ByQuery),
				chromedp.WaitVisible(`.plan-section a[href="/studio"]`, chromedp.ByQuery),
				chromedp.Poll(`(() => {
                    const grid = document.querySelector('.comparison-grid');
                    const plans = [...document.querySelectorAll('.comparison-grid > .plan-card')];
                    const free = document.querySelector('.plan-section a[href="/?view=kids"]');
                    if (!grid || !free || plans.length !== 3 || document.querySelectorAll('main h1').length !== 1) return false;
                    const [first, second, third] = plans.map(p => p.getBoundingClientRect());
                    return document.querySelector('main .public-intro h1')?.textContent === 'Pricing' &&
                        grid.getBoundingClientRect().bottom <= free.closest('.plan-section').getBoundingClientRect().top &&
                        (innerWidth <= 700 ? first.bottom <= second.top && second.bottom <= third.top :
                            first.right <= second.left && second.right <= third.left) &&
                        document.body.textContent.includes('Each AI edit costs') && document.documentElement.scrollWidth <= innerWidth;
                })()`, nil),
			); err != nil {
				t.Fatalf("public Studio and pricing at %dpx: %v", width, err)
			}
			if appsWidth != homeWidth {
				t.Fatalf("Home %dpx, Apps %dpx", homeWidth, appsWidth)
			}

			if err := chromedp.Run(ctx,
				chromedp.Navigate(server.URL+"/?hosted-test&view=kids"),
				chromedp.WaitVisible(".guest-kids-activity .embedded-app", chromedp.ByQuery),
				chromedp.Poll(publicTabContrast, nil, chromedp.WithPollingTimeout(3*time.Second)),
				chromedp.Poll(`(() => {
					const frame = document.querySelector('.guest-kids-activity .embedded-app');
					const box = frame.getBoundingClientRect();
					const intro = document.querySelector('.public-intro').getBoundingClientRect();
						const grid = document.querySelector('.guest-kids-grid');
					const apps = grid.querySelector('.guest-apps').getBoundingClientRect();
					return frame.src.includes('/apps/pattern-play?raw=1') &&
						!!grid.querySelector('a[href="/apps/pattern-play"]') &&
						box.width <= 560 && box.top >= intro.bottom + 12 && box.top < intro.bottom + 160 && box.height >= 360 && box.height <= 440 &&
						document.documentElement.scrollWidth <= innerWidth + 1 &&
						(innerWidth > 760 ? box.right <= apps.left : box.bottom <= apps.top);
				})()`, nil, chromedp.WithPollingTimeout(3*time.Second)),
			); err != nil {
				t.Fatalf("featured Kids app at %dpx: %v", width, err)
			}

			var switched bool
			if err := chromedp.Run(ctx, chromedp.Evaluate(`(()=>{
				const player=document.querySelector('[data-kids-player]');
				const tile=document.querySelector('[data-kids-catalogue] a[href="/apps/kids-draw"]');
				tile.click();
				const frame=player.querySelector('iframe');
				return player.querySelectorAll('a,button').length===1 &&
					player.querySelector('a').textContent==='Open App' &&
					frame.hasAttribute('sandbox') && frame.src.endsWith('/apps/kids-draw?raw=1') &&
					player.querySelector('a').getAttribute('href')==='/apps/kids-draw' &&
					location.search.includes('view=kids');
			})()`, &switched)); err != nil || !switched {
				t.Fatalf("switching Kids activity at %dpx: %v", width, err)
			}
		})
	}
}

func testHomeEntryBrowser(t *testing.T) {
	browser := os.Getenv("CHROME_PATH")
	if testing.Short() || browser == "" {
		t.Skip("browser test requires CHROME_PATH")
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("MU_DOMAIN", "example.test")
	t.Setenv("MU_PUBLIC_DEMO", "true")
	mux := http.NewServeMux()
	mux.HandleFunc("/login", account.Login)
	mux.HandleFunc("/{$}", IndexHandler)
	mux.Handle("/", app.Serve())
	srv := httptest.NewServer(mux)
	defer srv.Close()
	alloc, stop := chromedp.NewExecAllocator(context.Background(), append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(browser), chromedp.Flag("no-sandbox", true))...)
	defer stop()
	ctx, closeBrowser := chromedp.NewContext(alloc)
	defer closeBrowser()
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	for _, mode := range []string{"false", "true"} {
		t.Setenv("MU_PUBLIC_HOME", mode)
		selector := "form#login input[name=id]"
		if mode == "true" {
			selector = ".public-start [data-demo-form] textarea"
		}
		for _, width := range []int64{320, 390, 1280} {
			var ok bool
			if err := chromedp.Run(ctx, emulation.SetDeviceMetricsOverride(width, 820, 1, width < 700), chromedp.Navigate(srv.URL+"/"), chromedp.WaitVisible(selector, chromedp.ByQuery),
				chromedp.Evaluate(`document.documentElement.scrollWidth<=innerWidth && (location.pathname==='/login'? !document.querySelector('a[href="/signup"],footer'):!!document.querySelector('.public-start') && !document.querySelector('#guest-apps,#guest-services,#guest-live'))`, &ok)); err != nil || !ok {
				t.Fatalf("public=%s width=%d: %v", mode, width, err)
			}
		}
	}
}
