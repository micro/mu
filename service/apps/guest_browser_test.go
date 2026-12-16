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
	for _, slug := range []string{"app-9ab9d6ad-43aa-4173-b9a0-4d8fab2f8c70", "app-1adb557a-6a15-4ab8-b2e8-ab6700529a23", "app-33f98ff9-c170-449c-9141-cb28b99b4e72", "hello"} {
		a := &App{ID: "publish-test", AuthorID: "x402:example", Name: "Hello", Slug: slug, Public: true}
		unlistPublishChecks(a)
		unlistPublishChecks(a)
		if a.Public != (slug == "hello") || a.Unlisted == a.Public {
			t.Errorf("incorrect visibility for %s", slug)
		}
	}
}
