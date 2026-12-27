package apps

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/chromedp"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/market"
	"net/url"
)

func appBrowser(t *testing.T, edit http.HandlerFunc) (context.Context, string) {
	t.Helper()
	chrome := os.Getenv("CHROME_PATH")
	if testing.Short() || chrome == "" {
		t.Skip("requires CHROME_PATH")
	}
	t.Setenv("HOME", t.TempDir())
	a := deviceFixture(t)
	a.Name = "An app with a very long title that should leave space for all the controls"
	auth.SetAccountForTest(&auth.Account{ID: a.AuthorID, Approved: true})
	t.Cleanup(func() { auth.RemoveAccountForTest(a.AuthorID) })
	session, err := auth.CreateSession(a.AuthorID)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { auth.EndSession(session.Token) })
	assets := app.Serve()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
		if r.URL.Path == "/mu.css" || r.URL.Path == "/mu.js" {
			assets.ServeHTTP(w, r)
			return
		}
		if r.URL.Path == "/session" {
			app.RespondJSON(w, map[string]string{"account": a.AuthorID})
			return
		}
		if edit != nil && r.URL.Path == "/apps/"+a.Slug+"/ai-edit" {
			edit(w, r)
			return
		}
		Handler(w, r)
	}))
	t.Cleanup(server.Close)
	alloc, stop := chromedp.NewExecAllocator(context.Background(), append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(chrome),
		chromedp.NoSandbox)...)
	t.Cleanup(stop)
	ctx, closeBrowser := chromedp.NewContext(alloc)
	t.Cleanup(closeBrowser)
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	t.Cleanup(cancel)
	return ctx, server.URL + "/apps/" + a.Slug
}

func TestAppSharingBrowser(t *testing.T) {
	ctx, base := appBrowser(t, nil)
	for _, width := range []int64{320, 390, 1440} {
		var ok bool
		err := chromedp.Run(ctx,
			emulation.SetDeviceMetricsOverride(width, 850, 1, width < 600),
			chromedp.Navigate(base),
			chromedp.WaitVisible("#device-share", chromedp.ByQuery),
			chromedp.Evaluate(`(()=>{
    document.querySelector('install').hidden=true;
    document.querySelector('#device-install').hidden=false;
    const bar=document.querySelector('.app-home-bar');
    const title=bar.querySelector('.record-title').getBoundingClientRect();
    return Math.abs(title.left+title.width/2-innerWidth/2)<1 && !!bar.querySelector('a[href$="/edit"]') && bar.offsetHeight<65 && bar.scrollWidth<=innerWidth && bar.querySelector('.record-title').offsetWidth>30 &&
      [...bar.querySelectorAll('a,button')].every(el=>el.offsetWidth>0 && el.getBoundingClientRect().right<=innerWidth)
  })()`, &ok))
		if err != nil || !ok {
			t.Fatalf("app bar at %d: %v, %v", width, ok, err)
		}
		err = chromedp.Run(ctx,
			chromedp.Navigate(base+"/share"),
			chromedp.WaitVisible("[data-app-copy-link]", chromedp.ByQuery),
			chromedp.Evaluate(`(()=>{
    document.querySelector('[data-app-share-status]').textContent='https://example.org/apps/'+'a'.repeat(100);
    return document.documentElement.scrollWidth<=innerWidth && !document.querySelector('[name=pricing]') && document.querySelectorAll('input[name=visibility]').length===3 &&
      document.querySelector('input[name=visibility]:checked').value==='public'
  })()`, &ok))
		if err != nil || !ok {
			t.Fatalf("share view at %d: %v, %v", width, ok, err)
		}
	}
}

func TestAppPricingBrowser(t *testing.T) {
	ctx, base := appBrowser(t, nil)
	t.Setenv("STRIPE_SECRET_KEY", "sk_test")
	t.Setenv("STRIPE_CONNECT_WEBHOOK_SECRET", "whsec_test")
	old := market.Stripe
	defer func() { market.Stripe = old }()
	market.Stripe = func(context.Context, string, string, url.Values, string, string, any) error {
		t.Error("unexpected network call")
		return nil
	}
	for _, width := range []int64{360, 1280} {
		var ok bool
		err := chromedp.Run(ctx, emulation.SetDeviceMetricsOverride(width, 800, 1, false), chromedp.Navigate(base+"/share"), chromedp.Click(`a[href$="?view=payments"]`, chromedp.ByQuery), chromedp.WaitVisible("input[value=once]", chromedp.ByQuery), chromedp.Evaluate(`(()=>{
const form=document.querySelector('.app-sharing form');
form.querySelector('[value=once]').click();
const field=form.elements.usd;
field.value='9.99';field.dispatchEvent(new Event('input',{bubbles:true}));
return !!field.offsetWidth && !form.elements.credits.offsetWidth && document.querySelector('[data-estimate]').textContent.includes('$8.99') && document.documentElement.scrollWidth<=innerWidth;
})()`, &ok))
		if err != nil || !ok {
			t.Fatalf("price estimate at %d: %v %v", width, ok, err)
		}
	}
}

func TestInAppPricingBrowser(t *testing.T) {
	ctx, base := appBrowser(t, nil)
	for _, mode := range []string{"request", "once"} {
		var selected string
		if err := chromedp.Run(ctx,
			emulation.SetDeviceMetricsOverride(360, 800, 1, true),
			chromedp.Navigate(base+"/share"), chromedp.Click(`a[href$="?view=payments"]`, chromedp.ByQuery),
			chromedp.Click(`a[href$="/items?mode=`+mode+`"]`, chromedp.ByQuery),
			chromedp.WaitVisible(`select[name="mode"]`, chromedp.ByQuery),
			chromedp.Evaluate(`document.querySelector('select[name="mode"]').value`, &selected),
		); err != nil || selected != mode {
			t.Fatalf("wanted %s, got %s: %v", mode, selected, err)
		}
	}
}
