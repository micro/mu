package server

import (
	"context"
	"fmt"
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
	"mu/home"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/service"
	"mu/service/apps"
	"mu/service/news"
	"mu/studio"
	"mu/x402"
)

func TestLandingCanvasBrowser(t *testing.T) {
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
	t.Setenv("STRIPE_SECRET_KEY", "test-only")
	t.Setenv("STRIPE_WEBHOOK_SECRET", "test-only")
	const owner = auth.OperatorID
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true})
	defer auth.RemoveAccountForTest(owner)
	if _, err := apps.CreateApp(owner, "Shopping List", "hub-shopping-list", "", "", "<p>Shopping list</p>", "", 0, true); err != nil {
		t.Fatal(err)
	}
	for i := range 20 {
		if _, err := apps.CreateApp(owner, fmt.Sprintf("Test app %02d", i), fmt.Sprintf("hub-test-app-%02d", i), "", "", "<p>Free app</p>", "", 0, true); err != nil {
			t.Fatal(err)
		}
	}
	auth.SetAccountForTest(&auth.Account{ID: "asim", Approved: true})
	defer auth.RemoveAccountForTest("asim")
	if fixture, err := apps.CreateApp("asim", "Pattern Play", "pattern-play", "", "kids", "<button>Choose a pattern</button>", "", 0, true); err != nil {
		t.Fatal(err)
	} else {
		fixture.Installation = &apps.Installation{Managed: true, Placements: []string{"kids-feature"}}
	}
	if _, err := apps.CreateApp("asim", "Draw", "kids-draw", "", "kids", "<p>Draw</p>", "", 0, true); err != nil {
		t.Fatal(err)
	}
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
					preview := guestStartHTML(home.PublicTiles(apps.Public()), guestNewsHTML(posts), `<article class="preview-entry"><h3><a href="/blog/post?id=fixture">A story worth reading</a></h3><p>See what is new in the workspace today.</p></article>`, "", "", `<article class="preview-entry"><p>A short update from the community.</p></article>`)
					fmt.Fprint(w, app.ConsoleHTML("Micro · Home", preview, nil))
					return
				}
			}
			IndexHandler(w, r)
		case "/workspace-preview.png", "/feed-preview.png", "/account.png", "/apps.svg":
			http.ServeFile(w, r, "../app/html"+r.URL.Path)
		case "/agents":
			agent.RosterHandler(w, r)
		case "/apps":
			apps.Handler(w, r)
		case "/studio":
			studio.Handler(w, r)
		case "/x402":
			x402.AboutHandler(w, r)
		case "/pricing":
			r.Host = "micro.mu"
			PricingHandler(w, r)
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

	// Public navigation must remain distinguishable from the paper-white canvas,
	// including when the current tab changes, without scrolling sideways.
	const publicTabContrast = `(() => {
		const nav = document.querySelector('.public-app-hub > .page-menu');
		if (!nav) return false;
		const tabs = [...nav.querySelectorAll('a')];
		const active = tabs.filter(a => a.getAttribute('aria-current') === 'page');
		return tabs.length === 6 && active.length === 1 &&
			nav.scrollWidth <= nav.clientWidth + 1 &&
			tabs.every(a => {
				const style = getComputedStyle(a);
				return a === active[0]
					? style.backgroundColor === 'rgb(23, 23, 23)' && style.color === 'rgb(255, 255, 255)'
					: style.backgroundColor === 'rgb(255, 255, 255)' && style.color === 'rgb(23, 23, 23)';
			});
	})()`

	for _, width := range []int64{320, 390, 768, 1440} {
		t.Run(fmt.Sprintf("%dpx", width), func(t *testing.T) {
			var layout struct {
				Width              int64
				NavigationCount    int
				AreaCount          int
				HorizontalOverflow bool
			}
			err := chromedp.Run(ctx,
				emulation.SetDeviceMetricsOverride(width, 900, 1, width < 600),
				chromedp.Navigate(server.URL),
				chromedp.WaitVisible("#landing-includes", chromedp.ByQuery),
				chromedp.ScrollIntoView(`img[src="/feed-preview.png"]`, chromedp.ByQuery),
				chromedp.Poll(`(() => {
					const images = document.querySelectorAll(".landing-preview img");
					return images.length === 2 && [...images].every(img =>
						img.naturalWidth === Number(img.getAttribute("width")) &&
						img.naturalHeight === Number(img.getAttribute("height")));
				})()`, nil),
				chromedp.Evaluate(`(() => ({
					width: window.innerWidth,
					areaCount: document.querySelectorAll(".landing-areas dt").length,
					navigationCount: document.querySelectorAll(".landing-canvas nav, .canvas-apps, .canvas-ask, .canvas-widgets").length,
					horizontalOverflow: document.documentElement.scrollWidth > window.innerWidth + 1
				}))()`, &layout),
			)
			if err != nil {
				t.Fatal(err)
			}
			if layout.Width != width || layout.NavigationCount != 0 || layout.AreaCount != 6 || layout.HorizontalOverflow {
				t.Fatalf("unexpected product explanation layout: %+v", layout)
			}
			if err := chromedp.Run(ctx,
				chromedp.Navigate(server.URL+"/?hosted-test"),
				chromedp.WaitVisible(".public-app-hub", chromedp.ByQuery),
				chromedp.Poll(publicTabContrast, nil, chromedp.WithPollingTimeout(3*time.Second)),
				chromedp.Poll(`(() => {
					const appIcon = document.querySelector('.public-app-hub .launcher-tile img');
					return appIcon?.naturalWidth > 0 &&
						!!document.querySelector('.public-app-hub a[href="/apps?pricing=free"]') &&
						!!document.querySelector('header a[href="/login"]') &&
      !document.querySelector('.guest-start a[href="/signup"]') &&
      document.querySelector('header a[href="/signup"]').textContent==='Signup' &&
      document.querySelector('header a[href="/login"]').textContent==='Login' &&
      document.querySelector('footer a[href="https://heymicro.org/about/"]') &&
      document.querySelector('#guest-home-title').textContent==='Hey Micro' &&
      [...document.querySelectorAll('.public-app-hub>.page-menu a')].map(a=>a.textContent).join(' ')==='Home Kids Apps Agents Studio x402' &&
						document.documentElement.scrollWidth <= innerWidth &&
						!document.querySelector('header a[href="/pricing"]') && !!document.querySelector('footer a[href="/pricing"]') &&
						!!document.querySelector('.page-menu a[href="/studio"]') &&
						!!document.querySelector('a[href="/install"]') &&
						!document.querySelector('.home-story');
				})()`, nil),
			); err != nil {
				t.Fatalf("hosted workspace entry: %v", err)
			}
			if err := chromedp.Run(ctx, chromedp.Navigate(server.URL+"/?hosted-test&populated"), chromedp.WaitVisible("#guest-blog", chromedp.ByQuery)); err != nil {
				t.Fatal(err)
			}

			var guestLayoutOK bool
			if err := chromedp.Run(ctx, chromedp.Evaluate(`(() => {
                const assistant = document.querySelector('.guest-assistant');
                const news = document.querySelector('.guest-news');
                const apps = document.querySelector('.guest-apps');
                const blog = document.querySelector('#guest-blog');
                const first = news.getBoundingClientRect();
                const second = apps.getBoundingClientRect();
                const appTiles = [...apps.querySelectorAll('.launcher-tile')].filter(tile => tile.offsetHeight > 0);
                return !!document.querySelector('#guest-home-title') && assistant.getBoundingClientRect().bottom <= first.top &&
                    !document.querySelector('.guest-start details') && document.querySelector('[data-demo-form] textarea').value==='' &&
                    !!news.querySelector('a[href="/news"]') && !!blog?.querySelector('a[href="/blog"]') &&
                    blog.innerText.includes('A story worth reading') && blog.getBoundingClientRect().top >= first.bottom &&
                    appTiles.length >= 1 && appTiles.length <= 3 && appTiles.some(a=>a.textContent.includes('Make a shopping list')) &&
                    document.documentElement.scrollWidth <= innerWidth &&
                    (innerWidth > 760 ? first.right <= second.left && Math.abs(first.top-second.top)<1 : blog.getBoundingClientRect().bottom <= second.top);
			})()`, &guestLayoutOK)); err != nil || !guestLayoutOK {
				t.Fatalf("guest introduction layout at %dpx: %t (%v)", width, guestLayoutOK, err)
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
				emulation.SetFocusEmulationEnabled(true),
				chromedp.Focus(".guest-assistant textarea", chromedp.ByQuery),
				chromedp.Poll(`(() => {
					const field = document.querySelector('.guest-assistant textarea');
					const style = getComputedStyle(field);
					return field.matches(':focus') && style.outlineStyle === 'none' && style.boxShadow.includes('inset');
				})()`, nil, chromedp.WithPollingTimeout(3*time.Second)),
			); err != nil {
				t.Fatalf("guest field focus at %dpx: %v", width, err)
			}
			var homeWidth, walletWidth, appsWidth int
			const hubWidth = `document.querySelector('.public-app-hub').offsetWidth`
			if err := chromedp.Run(ctx,
				chromedp.Evaluate(hubWidth, &homeWidth),
				chromedp.Click(`.page-menu a[href="/x402"]`, chromedp.ByQuery),
				chromedp.WaitVisible(`.wallet-guide h1`, chromedp.ByQuery),
				chromedp.Poll(publicTabContrast, nil, chromedp.WithPollingTimeout(3*time.Second)),
				chromedp.Evaluate(hubWidth, &walletWidth),
			); err != nil || walletWidth != homeWidth {
				t.Fatalf("Home %dpx, x402 %dpx: %v", homeWidth, walletWidth, err)
			}
			if err := chromedp.Run(ctx,
				chromedp.Click(`.page-menu a[href="/apps"]`, chromedp.ByQuery),
				chromedp.WaitVisible(`.page-menu a[href="/apps"][aria-current="page"]`, chromedp.ByQuery),
				chromedp.Poll(publicTabContrast, nil, chromedp.WithPollingTimeout(3*time.Second)),
				chromedp.Evaluate(hubWidth, &appsWidth),
				chromedp.WaitVisible(`.app-directory-form [data-app-sort]`, chromedp.ByQuery),
				chromedp.Poll(`!!document.querySelector('main > .public-app-hub:first-child > .page-menu:first-child + .guest-welcome h1') && document.querySelectorAll('main h1').length === 1 && document.documentElement.scrollWidth <= innerWidth && document.querySelector('.page-menu').scrollWidth <= document.querySelector('.page-menu').clientWidth`, nil, chromedp.WithPollingTimeout(3*time.Second)),
				chromedp.Click(`.page-menu a[href="/agents"]`, chromedp.ByQuery),
				chromedp.WaitVisible(`.page-menu a[href="/agents"][aria-current="page"]`, chromedp.ByQuery),
				chromedp.Poll(publicTabContrast, nil, chromedp.WithPollingTimeout(3*time.Second)),
				chromedp.WaitVisible(`#guest-agents-title`, chromedp.ByQuery),
				chromedp.Poll(`document.querySelectorAll('main h1').length === 1 &&
                  document.querySelectorAll('.guest-discover > .record-card').length === 3 &&
                  !!document.querySelector('.guest-welcome a[href="/signup?redirect=%2Fagents"]') &&
                  document.documentElement.scrollWidth <= innerWidth`, nil, chromedp.WithPollingTimeout(3*time.Second)),
				chromedp.Click(`.page-menu a[href="/studio"]`, chromedp.ByQuery),
				chromedp.WaitVisible("#guest-studio-title", chromedp.ByQuery),
				chromedp.Poll(publicTabContrast, nil, chromedp.WithPollingTimeout(3*time.Second)),
				chromedp.Click(`.studio-rhyme input[value="3"]`, chromedp.ByQuery),
				chromedp.WaitVisible(`.studio-rhyme [aria-live] span:last-child`, chromedp.ByQuery),
				chromedp.Poll(`(() => {
                    const intro = document.querySelector('.guest-welcome');
                    const cards = document.querySelectorAll('.guest-discover > .record-card');
                    const grid = document.querySelector('.guest-discover');
                    const examples = document.querySelector('#studio-examples')?.closest('section');
                    return grid && examples &&
                        examples.getBoundingClientRect().top - grid.getBoundingClientRect().bottom === parseFloat(getComputedStyle(grid).rowGap) &&
                        !!intro?.querySelector('#guest-studio-title') && cards.length === 3 &&
                        intro.getBoundingClientRect().bottom < cards[0].getBoundingClientRect().top;
                })()`, nil),
				chromedp.WaitVisible(`.page-menu a[href="/studio"][aria-current="page"]`, chromedp.ByQuery),
				chromedp.Poll(`getComputedStyle(document.body).backgroundColor === 'rgb(250, 248, 243)' && getComputedStyle(document.querySelector('.record-card')).backgroundColor === 'rgb(255, 255, 255)' && document.documentElement.scrollWidth <= innerWidth`, nil),
				chromedp.Click(`footer a[href="/pricing"]`, chromedp.ByQuery),
				chromedp.WaitVisible(`.plan-section a[href="/studio"]`, chromedp.ByQuery),
				chromedp.Poll(`(() => {
                    const grid = document.querySelector('.comparison-grid');
                    const plans = [...document.querySelectorAll('.comparison-grid > .plan-card')];
                    const free = document.querySelector('.plan-section a[href="/?view=kids"]');
                    if (!grid || !free || plans.length !== 3 || document.querySelectorAll('main h1').length !== 1) return false;
                    const [first, second, third] = plans.map(p => p.getBoundingClientRect());
                    return grid.previousElementSibling?.querySelector('h1')?.textContent === 'Pay for the AI you use' &&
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
					const intro = document.querySelector('#guest-kids-title').closest('section').getBoundingClientRect();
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
