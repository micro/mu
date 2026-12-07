package apps

import (
	"context"
	"fmt"
	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/chromedp"
	"mu/internal/app"
	"mu/internal/auth"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

func TestAppUpdatesBrowser(t *testing.T) {
	chrome := os.Getenv("CHROME_PATH")
	if testing.Short() || chrome == "" {
		t.Skip("requires CHROME_PATH")
	}
	a, e, _, _ := updateFixture(t)
	t.Setenv("APPS_CATALOG_URL", a.Installation.Catalog)
	catalogCache.Lock()
	catalogCache.snapshot = catalogSnapshot{URL: a.Installation.Catalog, Fetched: time.Now(), Entries: []catalogEntry{e}}
	catalogCache.lastErr = nil
	catalogCache.Unlock()
	auth.SetAccountForTest(&auth.Account{ID: "owner", Admin: true, Approved: true})
	defer auth.RemoveAccountForTest("owner")
	session, err := auth.CreateSession("owner")
	if err != nil {
		t.Fatal(err)
	}
	defer auth.EndSession(session.Token)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/apps/-/updates" {
			r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
			updatesHandler(w, r)
			return
		}
		app.Serve().ServeHTTP(w, r)
	}))
	defer server.Close()
	alloc, stop := chromedp.NewExecAllocator(context.Background(), append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(chrome), chromedp.Flag("no-sandbox", true))...)
	defer stop()
	ctx, closeBrowser := chromedp.NewContext(alloc)
	defer closeBrowser()
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	for _, width := range []int64{320, 390, 1440} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			var overflow bool
			if err := chromedp.Run(ctx, emulation.SetDeviceMetricsOverride(width, 900, 1, width < 600), chromedp.Navigate(server.URL+"/apps/-/updates"), chromedp.WaitVisible("form", chromedp.ByQuery), chromedp.Evaluate("document.documentElement.scrollWidth>window.innerWidth+1", &overflow)); err != nil {
				t.Fatal(err)
			}
			if overflow {
				t.Fatal("horizontal overflow")
			}
			if dir := os.Getenv("APP_UPDATE_SCREENSHOTS"); dir != "" {
				var shot []byte
				if err := chromedp.Run(ctx, chromedp.FullScreenshot(&shot, 90)); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(fmt.Sprintf("%s/updates-%d.png", dir, width), shot, 0600); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}
