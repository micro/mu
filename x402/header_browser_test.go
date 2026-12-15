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
 return getComputedStyle(h).backgroundColor==="rgb(17, 19, 21)" &&
 buttons.length===(location.search?8:6) && Math.abs(rects[0].left-box.left)<1 &&
 buttons.every(el=>getComputedStyle(el).color==="rgb(231, 233, 236)") &&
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
