package studio

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/chromedp"
	"mu/service/apps"
)

func TestStudioProjectLayout(t *testing.T) {
	browser := os.Getenv("CHROME_PATH")
	if browser == "" || testing.Short() {
		t.Skip("requires CHROME_PATH")
	}
	css, err := os.ReadFile("../internal/app/html/mu.css")
	if err != nil {
		t.Fatal(err)
	}
	items := []apps.SavedApp{
		{Name: strings.Repeat("LongProject", 5), Slug: "long", Visibility: "Public", Launches: 12345, XYZ: true},
		{Name: "Reel", Slug: "reel", Visibility: "Pending review", Pricing: "Free", ListingGaps: []string{"description", "icon"}},
	}
	page := "<!doctype html><meta name=viewport content='width=device-width'><style>" + string(css) + "</style><body class=studio-page><main>" + projectList(items, false) + projectList(items, true) + "</main>"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(page))
	}))
	defer srv.Close()
	opts := append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(browser), chromedp.Flag("disable-dev-shm-usage", true))
	alloc, stop := chromedp.NewExecAllocator(context.Background(), opts...)
	defer stop()
	ctx, closeBrowser := chromedp.NewContext(alloc)
	defer closeBrowser()
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	for _, width := range []int64{320, 360, 390, 412, 768, 1280} {
		var ok bool
		err := chromedp.Run(ctx, emulation.SetDeviceMetricsOverride(width, 900, 1, width < 700), chromedp.Navigate(srv.URL), chromedp.Evaluate(`(()=>{
 const rows=Array.from(document.querySelectorAll('.reading-row'))
 return rows.length===2 && document.documentElement.scrollWidth<=innerWidth && rows.every(row=>{
 const box=el=>el.getBoundingClientRect()
 const [project,preview]=row.querySelectorAll('a')
 const info=box(row.querySelector('.record-title').parentElement)
 const meta=box(row.querySelector('.text-muted'))
 const left=box(project), right=box(preview)
 return info.width>=row.clientWidth*.55 && right.right<=box(row).right+1 &&
 (innerWidth>600 ? right.left>=left.right+8 : left.top>=meta.bottom+8 && right.top>=meta.bottom+8 && (right.left>=left.right+8 || right.top>=left.bottom+8))
 })
})()`, &ok))
		if err != nil || !ok {
			t.Errorf("project details or actions crowded at %dpx (browser error %v)", width, err)
		}
	}
}
