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
)

func TestLandingCanvasBrowser(t *testing.T) {
	browser := os.Getenv("CHROME_PATH")
	if testing.Short() || browser == "" {
		t.Skip("browser test requires CHROME_PATH")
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
				chromedp.WaitVisible(".workspace-entry-choices", chromedp.ByQuery),
				chromedp.Poll(`(() => {
					const links = [...document.querySelectorAll(".workspace-entry-choices a")];
					return links.length === 2 && links[0].getAttribute("href") === "/login" &&
						links[1].getAttribute("href") === "/apps?pricing=free" &&
						links.every(link => link.querySelector("img").naturalWidth > 0) &&
						document.documentElement.scrollWidth <= innerWidth &&
						!document.querySelector('a[href*="heymicro.org"], a[href="/pricing"]');
				})()`, nil),
			); err != nil {
				t.Fatalf("hosted workspace entry: %v", err)
			}
		})
	}
}
