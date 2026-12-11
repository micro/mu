package server

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/chromedp"
	"mu/internal/auth"
	"mu/service/apps"
)

func TestLandingCanvasBrowser(t *testing.T) {
	browser := os.Getenv("CHROME_PATH")
	if testing.Short() || browser == "" {
		t.Skip("browser test requires CHROME_PATH")
	}
	t.Setenv("HOME", t.TempDir())
	const owner = "public-hub-browser-fixture"
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true})
	defer auth.RemoveAccountForTest(owner)
	if _, err := apps.CreateApp(owner, "Shopping List", "hub-shopping-list", "", "", "<p>Shopping list</p>", "", 0, true); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			if r.URL.Query().Has("hosted-test") {
				r.Host = "micro.mu"
			}
			IndexHandler(w, r)
		case "/workspace-preview.png", "/feed-preview.png", "/account.png", "/apps.svg":
			http.ServeFile(w, r, "../app/html"+r.URL.Path)
		case "/apps/hub-shopping-list/icon.svg":
			apps.Handler(w, r)
		case "/mu.css":
			http.ServeFile(w, r, "../app/html/mu.css")
		default:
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
			if layout.Width != width || layout.NavigationCount != 0 || layout.AreaCount != 5 || layout.HorizontalOverflow {
				t.Fatalf("unexpected product explanation layout: %+v", layout)
			}
			if err := chromedp.Run(ctx,
				chromedp.Navigate(server.URL+"/?hosted-test"),
				chromedp.WaitVisible(".public-app-hub", chromedp.ByQuery),
				chromedp.Poll(`(() => {
					const appIcon = document.querySelector('.public-app-hub a[href="/apps/hub-shopping-list"] img');
					return appIcon?.naturalWidth > 0 &&
						!!document.querySelector('.public-app-hub a[href="/apps?pricing=free"]') &&
						!!document.querySelector('header a[href="/login"]') &&
						document.documentElement.scrollWidth <= innerWidth &&
						!document.querySelector('a[href*="heymicro.org"], a[href="/pricing"]');
				})()`, nil),
			); err != nil {
				t.Fatalf("hosted workspace entry: %v", err)
			}
			var guestLayoutOK bool
			if err := chromedp.Run(ctx, chromedp.Evaluate(`(() => {
				const intro = document.querySelector('.guest-welcome');
				const assistant = document.querySelector('.guest-assistant');
				const start = intro.getBoundingClientRect();
				const demo = assistant.getBoundingClientRect();
				const cards = [...document.querySelectorAll('.guest-discover > .section-card')];
				const video = document.querySelector('#guest-video .card-body');
				const rows = document.createElement('div');
				rows.className = 'preview-rows';
				const thumb = document.createElement('div');
				thumb.className = 'thumbnail';
				rows.append(thumb);
				video.replaceChildren(rows);
				const thumbStyle = getComputedStyle(thumb);
				return !!intro.querySelector('h1') && cards.length === 3 &&
					thumbStyle.borderBottomWidth === '0px' && thumbStyle.paddingTop === '0px' &&
					(innerWidth > 760
						? start.right <= demo.left && cards.every(card => card.offsetTop === cards[0].offsetTop)
						: start.bottom <= demo.top);
			})()`, &guestLayoutOK)); err != nil || !guestLayoutOK {
				t.Fatalf("guest introduction layout at %dpx: %t (%v)", width, guestLayoutOK, err)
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

		})
	}
}
