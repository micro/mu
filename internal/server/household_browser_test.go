package server

import (
	"context"
	"fmt"
	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/chromedp"
	"mu/account"
	"mu/internal/api"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/site"
	"mu/service/apps"
	host402 "mu/x402"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestHouseholdInstallationBrowser(t *testing.T) {
	if testing.Short() || os.Getenv("CHROME_PATH") == "" {
		t.Skip("browser test requires CHROME_PATH")
	}
	const owner = "household_browser"
	auth.SetAccountForTest(&auth.Account{ID: owner, Name: "Owner", Admin: true, Approved: true})
	defer auth.RemoveAccountForTest(owner)
	session, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
		w, done := app.TimeRequest(w, r)
		defer done()
		switch r.URL.Path {
		case "/mu.js", "/mu.css":
			http.ServeFile(w, r, filepath.Join("../app/html", filepath.Base(r.URL.Path)))
		case "/session":
			host402.SessionHandler(w, api.CredentialRequest(r))
		case "/developers":
			site.DevelopersHandler(w, r)
		case "/invite":
			account.InviteHandler(w, r)
		default:
			apps.Handler(w, r)
		}
	}))
	defer server.Close()
	for _, key := range []string{"PUBLIC_URL", "MU_DOMAIN", "APP_URL"} {
		t.Setenv(key, "localhost")
	}
	opts := append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(os.Getenv("CHROME_PATH")), chromedp.Flag("no-sandbox", true))
	alloc, cancel := chromedp.NewExecAllocator(context.Background(), opts...)
	defer cancel()
	ctx, cancel := chromedp.NewContext(alloc)
	defer cancel()
	ctx, cancel = context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	packagePath := filepath.Join(t.TempDir(), "app.json")
	if err := os.WriteFile(packagePath, []byte(`{"name":"Household test","html":"<h1>Installed locally</h1>"}`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, width := range []int64{390, 1440} {
		for _, route := range []string{"/developers", "/apps", "/apps/generate"} {
			if err := chromedp.Run(ctx, emulation.SetDeviceMetricsOverride(width, 900, 1, width < 700), chromedp.Navigate(server.URL+route), chromedp.WaitVisible("main h1", chromedp.ByQuery)); err != nil {
				t.Fatalf("navigate %s at %d: %v", route, width, err)
			}
			var valid bool
			if err := chromedp.Run(ctx, chromedp.Evaluate(`(()=>{if(document.documentElement.scrollWidth>innerWidth+1)return false; if(location.pathname==='/developers'){const cards=[...document.querySelectorAll('section.record-card')];return cards.length>=3 && cards.slice(1).every((c,i)=>c.getBoundingClientRect().top>cards[i].getBoundingClientRect().bottom)} if(location.pathname==='/apps')return !document.body.textContent.includes('More filters') && document.querySelector('nav[aria-label="App views"]').getBoundingClientRect().bottom < document.querySelector('input[name="q"]').getBoundingClientRect().top; return !!document.querySelector('textarea[name="description"]')})()`, &valid)); err != nil {
				t.Fatal(err)
			}
			if !valid {
				t.Fatalf("layout %s at %d", route, width)
			}
			if dir := os.Getenv("UI_SCREENSHOTS"); dir != "" {
				var image []byte
				if err := chromedp.Run(ctx, chromedp.CaptureScreenshot(&image)); err != nil {
					t.Fatal(err)
				}
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("discovery-%s-%d.png", strings.ReplaceAll(strings.Trim(route, "/"), "/", "-"), width)), image, 0600); err != nil {
					t.Fatal(err)
				}
			}
		}
		if err := chromedp.Run(ctx, emulation.SetDeviceMetricsOverride(width, 900, 1, width < 700), chromedp.Navigate(server.URL+"/apps/-/install"), chromedp.WaitVisible(`input[name="package"]`)); err != nil {
			t.Fatal(err)
		}
		var overflow bool
		if err := chromedp.Run(ctx, chromedp.Evaluate(`document.documentElement.scrollWidth > innerWidth+1`, &overflow)); err != nil {
			t.Fatal(err)
		}
		if overflow {
			t.Fatalf("install page overflows at %d", width)
		}
		if dir := os.Getenv("UI_SCREENSHOTS"); dir != "" {
			var image []byte
			if err := chromedp.Run(ctx, chromedp.CaptureScreenshot(&image)); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("install-%d.png", width)), image, 0600); err != nil {
				t.Fatal(err)
			}
		}
		attempt, stop := context.WithTimeout(ctx, 20*time.Second)
		if err := chromedp.Run(attempt, chromedp.SetUploadFiles(`input[name="package"]`, []string{packagePath}), chromedp.Click(`input[name="confirm"]`), chromedp.Click(`form[enctype="multipart/form-data"] button[type="submit"]`), chromedp.WaitVisible(`#app-frame`)); err != nil {
			stop()
			var diagnostic string
			_ = chromedp.Run(ctx, chromedp.Evaluate(`location.href + "\n" + document.body.innerText`, &diagnostic))
			t.Fatalf("installation: %v; page: %s", err, diagnostic)
		}
		stop()
		if err := chromedp.Run(ctx, chromedp.Navigate(server.URL+"/invite"), chromedp.WaitVisible(`input[name="email"]`), chromedp.SendKeys(`input[name="email"]`, "partner@example.org"), chromedp.Click(`form[action="/invite"] button[type="submit"]`), chromedp.WaitVisible(`input[readonly]`)); err != nil {
			t.Fatal(err)
		}
		var status string
		if err := chromedp.Run(ctx, chromedp.Text(`[role="status"]`, &status)); err != nil {
			t.Fatal(err)
		}
		if status == "" {
			t.Fatal("missing invitation delivery feedback")
		}
	}
	t.Run("KeepExistingAppOnHome", testKeepExistingAppOnHome)
}
