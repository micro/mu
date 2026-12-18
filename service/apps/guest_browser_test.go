package apps

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
)

func TestGuestAppWithoutCookies(t *testing.T) {
	chrome := os.Getenv("CHROME_PATH")
	if chrome == "" || testing.Short() {
		t.Skip("requires CHROME_PATH")
	}
	t.Setenv("HOME", t.TempDir())
	a := deviceFixture(t)
	a.HTML = `<!doctype html><html><head></head><body><script>
 (async()=>{await mu.store.set("score",7);parent.postMessage({loaded:await mu.store.get("score")},"*")})()
 </script></body></html>`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/mu.css" || r.URL.Path == "/mu.js" {
			http.ServeFile(w, r, "../../internal/app/html"+r.URL.Path)
			return
		}
		Handler(w, r)
	}))
	defer srv.Close()
	alloc, stop := chromedp.NewExecAllocator(context.Background(), append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(chrome), chromedp.NoSandbox)...)
	defer stop()
	ctx, closeBrowser := chromedp.NewContext(alloc)
	defer closeBrowser()
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	var launched bool
	if err := chromedp.Run(ctx, chromedp.ActionFunc(func(ctx context.Context) error {
		_, err := page.AddScriptToEvaluateOnNewDocument(`if(window===top){
 Object.defineProperty(document,"cookie",{get(){throw new DOMException("Blocked","SecurityError")}});
 addEventListener("message",e=>{if(e.data.loaded===7) window.guestReady=true})
 }`).Do(ctx)
		return err
	}), chromedp.Navigate(srv.URL+"/apps/"+a.Slug), chromedp.Evaluate(`document.querySelector("#app-frame").src.endsWith("?raw=1")`, &launched)); err != nil {
		t.Fatal(err)
	}
	if !launched {
		t.Fatal("cookie access blocked frame launch")
	}
	if err := chromedp.Run(ctx, chromedp.Poll("window.guestReady===true", nil)); err != nil {
		t.Fatal(err)
	}
}

func TestUnlistWalletPublish(t *testing.T) {
	for _, tc := range []struct {
		slug, name, id, author string
		retire                 bool
	}{
		{"app-wallet", "Any wallet app", "publish-test", "x402:example", true},
		{"app-account", "Account app", "publish-test", "account-owner", false},
		{"app-other", "Non-publication", "other-id", "x402:example", false},
	} {
		a := &App{ID: tc.id, AuthorID: tc.author, Name: tc.name, Slug: tc.slug, HTML: "original", Public: true}
		unlistWalletPublish(a)
		unlistWalletPublish(a)
		if a.Public == tc.retire || a.Unlisted != tc.retire || a.ID != tc.id || a.Slug != tc.slug || a.HTML != "original" || a.AuthorID != tc.author || a.Name != tc.name {
			t.Errorf("incorrect retirement of %+v", tc)
		}
	}
}

func TestGuestAppLinkBrowser(t *testing.T) {
	chrome := os.Getenv("CHROME_PATH")
	if chrome == "" || testing.Short() {
		t.Skip("requires CHROME_PATH")
	}
	t.Setenv("HOME", t.TempDir())
	a := deviceFixture(t)
	a.HTML = `<!doctype html><html><head></head><body><script>
 (async()=>{
 const link=await mu.apps.resolve('learning-companion',{app:mu.apps.params.app,raw:'0'});
 if(link.url==='/apps/learning-companion?mu.app=demo&mu.raw=0' &&
    typeof mu.apps.list==='function' && !mu.apps.params.other &&
    !await mu.apps.resolve('missing-target')){
   parent.postMessage('link-ready','*')
 }
 })()
 </script></body></html>`
	srv := httptest.NewServer(http.HandlerFunc(Handler))
	defer srv.Close()
	alloc, stop := chromedp.NewExecAllocator(context.Background(), append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(chrome), chromedp.NoSandbox)...)
	defer stop()
	ctx, closeBrowser := chromedp.NewContext(alloc)
	defer closeBrowser()
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	if err := chromedp.Run(ctx, chromedp.ActionFunc(func(ctx context.Context) error {
		_, err := page.AddScriptToEvaluateOnNewDocument(`if(window===top)addEventListener('message',e=>{if(e.data==='link-ready')window.ready=true})`).Do(ctx)
		return err
	}), chromedp.Navigate(srv.URL+"/apps/"+a.Slug+"?mu.app=demo&other=hidden"), chromedp.Poll("window.ready===true", nil)); err != nil {
		t.Fatal(err)
	}
}
