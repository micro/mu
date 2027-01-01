package apps

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

// Use a real opaque frame. Only the host may launch a returned job, after
// fresh approval. Intercept the final anchor so the test never leaves localhost.
func TestJobLinkBrowser(t *testing.T) {
	chrome := os.Getenv("CHROME_PATH")
	if chrome == "" || testing.Short() {
		t.Skip("requires CHROME_PATH")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch {
		case r.URL.Path == "/apps/scout/sdk/service":
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"items":[{"url":"https://board.test/job"}]}`))
		case r.URL.Query().Get("raw") == "1":
			w.Header().Set("Content-Security-Policy", sandboxCSP)
			w.Write([]byte(appShimJS + `<script>
  mu.service('web','Jobs',{}).then(async data=>{
    try{await mu.openJob('https://other.test/');return}catch{}
    await mu.openJob(data.items[0].url)
  })
  </script>`))
		case r.URL.Path == "/apps/scout":
			w.Write([]byte(sandboxPage("scout", "Scout", "owner", "", "") + `<script>
  HTMLAnchorElement.prototype.click=function(){window.launched=[this.href,this.target,this.rel]}
  </script>`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	opts := append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(chrome))
	alloc, stop := chromedp.NewExecAllocator(context.Background(), opts...)
	defer stop()
	ctx, done := chromedp.NewContext(alloc)
	defer done()
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	err := chromedp.Run(ctx, chromedp.Navigate(srv.URL+"/apps/scout"),
		chromedp.WaitVisible("#app-permission-allow"),
		chromedp.Click("#app-permission-allow"),
		chromedp.Poll(`!window.launched && document.querySelector('#app-permission-body').textContent.includes("board.test")`, nil),
		chromedp.Click("#app-permission-allow"),
		chromedp.Poll(`window.launched?.join('|')==='https://board.test/job|_blank|noopener noreferrer'`, nil))
	if err != nil {
		t.Fatal(err)
	}
}
