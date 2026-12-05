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
			IndexHandler(w, r)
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
				Width int64
				Items []struct {
					Label      string
					Left, Top  float64
					FitsInTile bool
				}
				HorizontalOverflow bool
			}
			err := chromedp.Run(ctx,
				emulation.SetDeviceMetricsOverride(width, 900, 1, width < 600),
				chromedp.Navigate(server.URL),
				chromedp.WaitVisible(".canvas-apps .launcher-tile", chromedp.ByQuery),
				chromedp.Evaluate(`(() => ({
					width: window.innerWidth,
					items: Array.from(document.querySelectorAll(".canvas-apps .launcher-tile"), tile => {
						const {left, top, right} = tile.getBoundingClientRect();
						const label = tile.querySelector("span");
						const box = label.getBoundingClientRect();
						return {label: label.textContent, left, top, fitsInTile: box.left >= left && box.right <= right};
					}),
					horizontalOverflow: document.documentElement.scrollWidth > window.innerWidth + 1
				}))()`, &layout),
			)
			if err != nil {
				t.Fatal(err)
			}
			want := [...]string{"Home", "Apps", "Inbox", "Agents", "Services"}
			if layout.Width != width || len(layout.Items) != len(want) || layout.HorizontalOverflow {
				t.Fatalf("unexpected landing preview layout: %+v", layout)
			}
			for i, item := range layout.Items {
				if item.Label != want[i] || item.Top != layout.Items[0].Top || !item.FitsInTile || i > 0 && item.Left <= layout.Items[i-1].Left {
					t.Fatalf("expected all five app links to fit in one ordered row: %+v", layout.Items)
				}
			}
		})
	}
}
