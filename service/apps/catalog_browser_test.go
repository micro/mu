package apps

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/chromedp"
	"mu/internal/auth"
)

func TestCatalogBrowser(t *testing.T) {
	browser := os.Getenv("CHROME_PATH")
	if testing.Short() || browser == "" {
		t.Skip("requires CHROME_PATH")
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("APPS_CATALOG_URL", "https://catalog.test/browser.json")
	const owner = "catalog-browser-admin"
	auth.SetAccountForTest(&auth.Account{ID: owner, Name: "Installer", Admin: true, Approved: true})
	defer auth.RemoveAccountForTest(owner)
	session, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	defer auth.EndSession(session.Token)
	entry, packageBody := catalogTestData(t, "catalog-browser-app")
	entry.Description = "An app discovered from the catalogue."
	entry.Icon = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><circle cx="32" cy="32" r="30" fill="green"/></svg>`
	fetch := func(_ context.Context, target string, _ int64) ([]byte, error) {
		if target == "https://catalog.test/browser.json" {
			return json.Marshal([]catalogEntry{entry})
		}
		return packageBody, nil
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
		switch r.URL.Path {
		case "/apps/-/catalog":
			serveCatalog(w, r, fetch)
		case "/session":
			auth.SetCSRFCookie(w, r)
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]string{"account": owner, "type": "session"})
		case "/mu.js":
			http.ServeFile(w, r, "../../internal/app/html/mu.js")
		case "/mu.css":
			http.ServeFile(w, r, "../../internal/app/html/mu.css")
		default:
			Handler(w, r)
		}
	}))
	defer server.Close()
	allocator, stop := chromedp.NewExecAllocator(context.Background(), append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(browser), chromedp.NoSandbox)...)
	defer stop()
	browserCtx, closeBrowser := chromedp.NewContext(allocator)
	defer closeBrowser()
	ctx, cancel := context.WithTimeout(browserCtx, 30*time.Second)
	defer cancel()
	for _, width := range []int64{390, 1440} {
		var overflow bool
		if err := chromedp.Run(ctx, emulation.SetDeviceMetricsOverride(width, 900, 1, width < 600), chromedp.Navigate(server.URL+"/apps/-/catalog"), chromedp.WaitVisible(`.app-directory-card button[type="submit"]`, chromedp.ByQuery), chromedp.Evaluate(`document.documentElement.scrollWidth > innerWidth+1`, &overflow)); err != nil {
			t.Fatal(err)
		}
		if overflow {
			t.Fatalf("catalogue overflows at %d", width)
		}
		if dir := os.Getenv("UI_SCREENSHOTS"); dir != "" {
			var png []byte
			if err := chromedp.Run(ctx, chromedp.FullScreenshot(&png, 90)); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(dir, 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("catalog-%d.png", width)), png, 0644); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := chromedp.Run(ctx, chromedp.Click(`.app-directory-card button[type="submit"]`, chromedp.ByQuery), chromedp.WaitVisible(`#app-frame`, chromedp.ByQuery)); err != nil {
		t.Fatal(err)
	}
	installed := GetApp(entry.Slug)
	if installed == nil || installed.AuthorID != owner || installed.Public {
		t.Fatal("browser installation failed ownership/privacy check")
	}
	for _, width := range []int64{320, 390, 1440} {
		var centred bool
		if err := chromedp.Run(ctx,
			emulation.SetDeviceMetricsOverride(width, 900, 1, width < 600),
			chromedp.Evaluate(`(() => {
				const bar=document.querySelector('.app-home-bar');
				const title=bar.querySelector('.record-title').getBoundingClientRect();
				const left=bar.firstElementChild.getBoundingClientRect(), right=bar.lastElementChild.getBoundingClientRect();
				return Math.abs(title.left+title.width/2-innerWidth/2)<1 && title.width>30 &&
					left.right<=title.left+1 && right.left>=title.right-1 && bar.scrollWidth<=innerWidth &&
					[...bar.querySelectorAll('a,button')].every(el=>el.offsetHeight>=44);
			})()`, &centred),
		); err != nil || !centred {
			t.Fatalf("installed app header at %dpx: centred=%t, error=%v", width, centred, err)
		}
	}
}

func TestCatalogBrowserDevice(t *testing.T) {
	browser := os.Getenv("CHROME_PATH")
	if browser == "" {
		t.Skip("requires CHROME_PATH")
	}
	t.Setenv("HOME", t.TempDir())
	a := deviceFixture(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/mu.js", "/mu.css":
			http.ServeFile(w, r, "../../internal/app/html"+r.URL.Path)
		default:
			Handler(w, r)
		}
	}))
	defer server.Close()
	allocator, stop := chromedp.NewExecAllocator(context.Background(), append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(browser), chromedp.NoSandbox)...)
	defer stop()
	browserCtx, closeBrowser := chromedp.NewContext(allocator)
	defer closeBrowser()
	ctx, cancel := context.WithTimeout(browserCtx, 30*time.Second)
	defer cancel()
	base := server.URL + "/apps/" + a.Slug
	for _, width := range []int64{390, 1440} {
		var ok bool
		if err := chromedp.Run(ctx,
			emulation.SetDeviceMetricsOverride(width, 900, 1, width < 600),
			chromedp.Navigate(base+"/?launch="+a.ID),
			chromedp.WaitVisible("#device-share", chromedp.ByQuery),
			chromedp.Evaluate(`document.querySelector('link[rel=manifest]').href === location.origin + '/apps/learning-companion/manifest.webmanifest' &&
				document.querySelector('#app-frame').contentDocument === null &&
				document.documentElement.scrollWidth <= innerWidth+1`, &ok),
		); err != nil || !ok {
			t.Fatalf("standalone shell at %d: %v, %v", width, ok, err)
		}
	}
}
