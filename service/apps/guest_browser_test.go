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

func TestUnlistPublishChecks(t *testing.T) {
	const canary = "app-07843a56-fc9a-4791-9b1a-76163b2dbc38"
	const canaryName = "x402 Discovery Canary 2026-12-17"
	const helloMicro = "app-2aee54fa-d4ff-4feb-b6d0-5e6b4b6de3f8"
	for _, tc := range []struct {
		slug, name, id, author string
		retire                 bool
	}{
		{"app-9ab9d6ad-43aa-4173-b9a0-4d8fab2f8c70", "Hello", "publish-test", "x402:example", true},
		{"app-1adb557a-6a15-4ab8-b2e8-ab6700529a23", "Hello", "publish-test", "x402:example", true},
		{"app-33f98ff9-c170-449c-9141-cb28b99b4e72", "Hello", "publish-test", "x402:example", true},
		{canary, canaryName, "publish-test", "x402:example", true},
		{helloMicro, "Hello Micro", "publish-test", "x402:example", true},
		{helloMicro, "Different app", "publish-test", "x402:example", false},
		{"other", "Hello Micro", "publish-test", "x402:example", false},
		{helloMicro, "Hello Micro", "publish-test", "account-owner", false},
		{"hello", "Hello", "publish-test", "x402:example", false},
		{"other", canaryName, "publish-test", "x402:example", false},
		{canary, "X402 Discovery", "publish-test", "x402:example", false},
		{canary, canaryName, "publish-test", "account-owner", false},
		{canary, canaryName, "other-id", "x402:example", false},
	} {
		a := &App{ID: tc.id, AuthorID: tc.author, Name: tc.name, Slug: tc.slug, HTML: "original", Public: true}
		unlistPublishChecks(a)
		unlistPublishChecks(a)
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
