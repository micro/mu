package apps

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/chromedp"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/result"
)

func TestConversationAppBrowser(t *testing.T) {
	browser := os.Getenv("CHROME_PATH")
	if testing.Short() || browser == "" {
		t.Skip("requires CHROME_PATH")
	}
	t.Setenv("HOME", t.TempDir())
	const owner = "conversation-app-browser"
	auth.SetAccountForTest(&auth.Account{ID: owner, Name: "Owner", Approved: true})
	defer auth.RemoveAccountForTest(owner)
	session, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	defer auth.EndSession(session.Token)
	fixtures := []*App{
		{Slug: "browser-compact-clock", ID: "browser-compact-clock", Name: "Unix Time", Public: true, AuthorID: "catalogue", HTML: `<!doctype html><html><head><meta name="mu-widget-size" content="compact"><style>body{margin:16px;font:16px system-ui}input{width:100%;max-width:100%;box-sizing:border-box}output{display:block;font:28px monospace;margin:16px 0}</style></head><body><label>Unix timestamp<output>1797456000</output></label><label>UTC date<input type="datetime-local"></label></body></html>`},
		{Slug: "browser-standard-app", ID: "browser-standard-app", Name: "Standard", Public: true, AuthorID: "catalogue", HTML: "<p>Standard app</p>"},
	}
	mutex.Lock()
	for _, a := range fixtures {
		apps[a.Slug] = a
	}
	mutex.Unlock()
	defer func() {
		mutex.Lock()
		defer mutex.Unlock()
		for _, a := range fixtures {
			delete(apps, a.Slug)
		}
	}()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, `<!doctype html><html><head><meta name="viewport" content="width=device-width,initial-scale=1"><link rel="stylesheet" href="/mu.css"></head><body><main><p>Here is the current Unix time.</p>`+app.Results([]result.Item{{Kind: "app", ID: fixtures[0].Slug, Title: fixtures[0].Name}, {Kind: "app", ID: fixtures[1].Slug, Title: fixtures[1].Name}})+`</main><script src="/mu.js"></script></body></html>`)
		case "/mu.js", "/mu.css":
			http.ServeFile(w, r, "../../internal/app/html"+r.URL.Path)
		default:
			Handler(w, r)
		}
	}))
	defer server.Close()
	alloc, stop := chromedp.NewExecAllocator(context.Background(), append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(browser), chromedp.NoSandbox)...)
	defer stop()
	bctx, closeBrowser := chromedp.NewContext(alloc)
	defer closeBrowser()
	ctx, cancel := context.WithTimeout(bctx, 45*time.Second)
	defer cancel()
	for _, width := range []int64{390, 1440} {
		if err := chromedp.Run(ctx, emulation.SetDeviceMetricsOverride(width, 900, 1, width < 600), chromedp.Navigate(server.URL),
			chromedp.Poll(`(()=>{const f=document.querySelector('iframe.conversation-app');const raw=f?.contentDocument?.querySelector('#app-frame');return f?.dataset.size==='compact'&&raw?.src.includes('raw=1')&&raw.contentDocument===null})()`, nil, chromedp.WithPollingTimeout(10*time.Second))); err != nil {
			t.Fatal(err)
		}
		var ok bool
		if err := chromedp.Run(ctx, chromedp.Evaluate(`(()=>{const [small,normal]=document.querySelectorAll('iframe.conversation-app');return Math.abs(small.getBoundingClientRect().height-280)<2&&Math.abs(normal.getBoundingClientRect().height-420)<2&&small.getBoundingClientRect().width<=541&&document.documentElement.scrollWidth<=innerWidth+1})()`, &ok)); err != nil || !ok {
			t.Fatalf("widget layout %d: %v %t", width, err, ok)
		}
		if dir := os.Getenv("UI_SCREENSHOTS"); dir != "" {
			var png []byte
			if err := chromedp.Run(ctx, chromedp.FullScreenshot(&png, 90)); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(dir, 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("conversation-app-%d.png", width)), png, 0644); err != nil {
				t.Fatal(err)
			}
		}
	}
}
