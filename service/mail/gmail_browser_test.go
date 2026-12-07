package mail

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
	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/google"
)

// Exercise real shared page assets with synthetic mail, without an operator's
// Google credentials or sending any message content to a model.
func TestGmailReaderBrowser(t *testing.T) {
	chrome := os.Getenv("CHROME_PATH")
	if testing.Short() || chrome == "" {
		t.Skip("requires CHROME_PATH")
	}
	const owner = "gmail_browser_check"
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true})
	defer auth.RemoveAccountForTest(owner)
	session, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	defer auth.EndSession(session.Token)
	google.Store(owner, "fixture@example.test", "fixture-only", []string{google.GmailScope})
	defer google.Store(owner, "fixture@example.test", "fixture-only", nil)
	search := func(_ context.Context, account, query, page string, limit int) (google.GmailPage, error) {
		if account != owner {
			return google.GmailPage{}, fmt.Errorf("unexpected account")
		}
		return google.GmailPage{Messages: []google.GmailMessage{{ID: "fixture", Subject: "Travel confirmation " + strings.Repeat("longsubject", 20), From: "sender@example.test", Date: "7 December 2026"}}}, nil
	}
	read := func(_ context.Context, account, id string) (google.GmailMessage, error) {
		if account != owner || id != "fixture" {
			return google.GmailMessage{}, fmt.Errorf("unexpected account or message")
		}
		return google.GmailMessage{Subject: "Travel confirmation", From: "sender@example.test", To: "fixture@example.test", Text: "Synthetic message body\n<img src=\"https://tracker.invalid/pixel\">"}, nil
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/inbox" {
			r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
			gmailPage(w, r, search, read)
			return
		}
		app.Serve().ServeHTTP(w, r)
	}))
	defer server.Close()
	alloc, stop := chromedp.NewExecAllocator(context.Background(), append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(chrome), chromedp.Flag("no-sandbox", true))...)
	defer stop()
	ctx, closeBrowser := chromedp.NewContext(alloc)
	defer closeBrowser()
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	for _, width := range []int64{320, 390, 1440} {
		for _, message := range []bool{false, true} {
			var overflow, tracker bool
			actions := []chromedp.Action{emulation.SetDeviceMetricsOverride(width, 900, 1, width < 600), chromedp.Navigate(server.URL + gmailURL), chromedp.WaitVisible(".collection-item", chromedp.ByQuery)}
			if message {
				actions = append(actions, chromedp.Click(".collection-item", chromedp.ByQuery), chromedp.WaitVisible("article .text", chromedp.ByQuery))
			}
			actions = append(actions, chromedp.Evaluate("document.documentElement.scrollWidth > innerWidth + 1", &overflow), chromedp.Evaluate("!!document.querySelector('img[src*=tracker]')", &tracker))
			if err := chromedp.Run(ctx, actions...); err != nil {
				t.Fatal(err)
			}
			if overflow || tracker {
				t.Fatalf("width %d message %t: overflow=%t tracker=%t", width, message, overflow, tracker)
			}
			if dir := os.Getenv("UI_SCREENSHOTS"); dir != "" {
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
				var image []byte
				if err := chromedp.Run(ctx, chromedp.FullScreenshot(&image, 90)); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("gmail-%d-message-%t.png", width, message)), image, 0600); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}
