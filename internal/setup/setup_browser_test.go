package setup

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"mu/internal/app"
	"mu/internal/auth"
)

func TestFirstAccountSetupWithoutSession(t *testing.T) {
	browser := os.Getenv("CHROME_PATH")
	if testing.Short() || browser == "" {
		t.Skip("requires CHROME_PATH")
	}
	t.Setenv("HOME", t.TempDir())
	defer auth.RemoveAccountForTest("setup_browser_check")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/setup":
			Handler(w, r)
		case "/":
			w.Write([]byte(`<h1 id="ready">Ready</h1>`))
		case "/session":
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"type":"guest"}`))
		default:
			app.Serve().ServeHTTP(w, r)
		}
	}))
	defer srv.Close()
	alloc, stop := chromedp.NewExecAllocator(context.Background(), append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(browser), chromedp.Flag("no-sandbox", true))...)
	defer stop()
	ctx, closeBrowser := chromedp.NewContext(alloc)
	defer closeBrowser()
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if err := chromedp.Run(ctx, chromedp.Navigate(srv.URL+"/setup"), chromedp.WaitVisible("input[name=username]", chromedp.ByQuery), chromedp.SendKeys("input[name=username]", "setup_browser_check", chromedp.ByQuery), chromedp.SendKeys("input[name=password]", "local-browser-test-password", chromedp.ByQuery), chromedp.Click("button[type=submit]", chromedp.ByQuery), chromedp.WaitVisible("#ready", chromedp.ByQuery)); err != nil {
		t.Fatal(err)
	}
	acc, err := auth.GetAccount("setup_browser_check")
	if err != nil || !acc.Admin {
		t.Fatal("first account was not created as admin")
	}
	// Setup remains closed once the first admin has been created.
	w := httptest.NewRecorder()
	Handler(w, httptest.NewRequest("GET", "/setup", nil))
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/login" {
		t.Fatal("setup remained open")
	}
}
