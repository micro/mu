package x402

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
	"mu/internal/quota"
)

func TestHostHeaderBrowser(t *testing.T) {
	chrome := os.Getenv("CHROME_PATH")
	if chrome == "" || testing.Short() {
		t.Skip("requires CHROME_PATH")
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("X402_HOST", "m3o.test")
	const user = "host-header-test"
	auth.SetAccountForTest(&auth.Account{ID: user, Approved: true})
	defer auth.RemoveAccountForTest(user)
	sess, err := auth.CreateSession(user)
	if err != nil {
		t.Fatal(err)
	}
	defer auth.EndSession(sess.Token)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Host = "m3o.test"
		if r.URL.Query().Has("member") {
			r.AddCookie(&http.Cookie{Name: sessionCookie, Value: sess.Token})
		}
		Handler(w, r)
	}))
	defer srv.Close()
	alloc, stop := chromedp.NewExecAllocator(context.Background(), append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(chrome), chromedp.NoSandbox)...)
	defer stop()
	ctx, closeBrowser := chromedp.NewContext(alloc)
	defer closeBrowser()
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	for _, width := range []int64{320, 360, 390, 640, 641, 768, 1440} {
		for _, query := range []string{"", "?member"} {
			var ok bool
			if err := chromedp.Run(ctx, emulation.SetDeviceMetricsOverride(width, 850, 1, width < 650), chromedp.Navigate(srv.URL+"/"+query), chromedp.WaitVisible("header .brand", chromedp.ByQuery), chromedp.Evaluate(`(()=>{
 const h=document.querySelector("header"),box=h.getBoundingClientRect(),buttons=[...h.querySelectorAll("a,button")],rects=buttons.map(el=>el.getBoundingClientRect());
 return getComputedStyle(h).backgroundColor==="rgb(250, 249, 245)" &&
 buttons.length===(location.search?8:6) && Math.abs(rects[0].left-box.left)<1 &&
 buttons.every(el=>getComputedStyle(el).color==="rgb(24, 24, 29)") &&
 rects.every((r,i)=>r.height>=44&&r.left>=box.left-1&&r.right<=box.right+1&&r.bottom<=box.bottom&&rects.slice(0,i).every(o=>o.right<=r.left||o.bottom<=r.top)) &&
 box.height<=(innerWidth<=640&&location.search?102:70);
 })()`, &ok)); err != nil {
				t.Fatal(err)
			}
			if dir := os.Getenv("UI_SCREENSHOTS"); dir != "" {
				var shot []byte
				if err := chromedp.Run(ctx, chromedp.Screenshot("header", &shot, chromedp.ByQuery)); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(fmt.Sprintf("%s/header-%d-%t.png", dir, width, query != ""), shot, 0600); err != nil {
					t.Fatal(err)
				}
			}
			if !ok {
				t.Errorf("header contrast or layout at %dpx, signed in %t", width, query != "")
			}
		}
	}
}

func TestDeveloperExamplesBrowser(t *testing.T) {
	chrome := os.Getenv("CHROME_PATH")
	if chrome == "" || testing.Short() {
		t.Skip("requires CHROME_PATH")
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("X402_HOST", "m3o.com")
	t.Setenv("MU_DOMAIN", "micro.mu")
	t.Setenv("X402_PAY_TO", "0x2222222222222222222222222222222222222222")
	old := quota.Enabled
	defer func() { quota.Enabled = old }()
	quota.Enabled = func() bool { return true }
	if err := quota.LoadFromTree(); err != nil {
		t.Fatal(err)
	}
	registerHostTools(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { r.Host = "m3o.com"; Handler(w, r) }))
	defer srv.Close()
	alloc, stop := chromedp.NewExecAllocator(context.Background(), append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(chrome), chromedp.NoSandbox)...)
	defer stop()
	ctx, closeBrowser := chromedp.NewContext(alloc)
	defer closeBrowser()
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	for _, width := range []int64{320, 390, 768, 1440} {
		for i, path := range []string{"/", "/tools/weather_forecast", "/api", "/pricing", "/tools", "/endpoints"} {
			var overflow string
			if err := chromedp.Run(ctx, emulation.SetDeviceMetricsOverride(width, 900, 1, width < 650), chromedp.Navigate(srv.URL+path), chromedp.WaitVisible("main", chromedp.ByQuery), chromedp.Evaluate(`document.documentElement.scrollWidth>innerWidth?[...document.querySelectorAll('main *')].filter(e=>e.getBoundingClientRect().right>innerWidth).map(e=>e.tagName+'.'+e.className).slice(0,6).join(',')||'page':''`, &overflow)); err != nil {
				t.Fatal(err)
			}
			if overflow != "" {
				t.Errorf("%s %d overflows %s", path, width, overflow)
			}
			if dir := os.Getenv("HOST_CAPTURE"); dir != "" {
				var shot []byte
				if err := chromedp.Run(ctx, chromedp.CaptureScreenshot(&shot)); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(fmt.Sprintf("%s/site-%d-%d.png", dir, width, i), shot, 0600); err != nil {
					t.Fatal(err)
				}
			}
			if i < 3 {
				var ok bool
				if err := chromedp.Run(ctx, chromedp.Evaluate(`(()=>{for(const [key,match] of [['mcp','tools/call'],['pay','PAYMENT-SIGNATURE'],['rest','curl -i']]){const l=document.querySelector('label[for="example-'+key+'"]');if(!l)return false;l.click();const el=l.nextElementSibling;if(!el.offsetHeight||!el.innerText.includes(match))return false}return true})()`, &ok)); err != nil {
					t.Fatal(err)
				}
				if !ok {
					t.Errorf("example switch failed at %s %d", path, width)
				}
			}
		}
	}
}
