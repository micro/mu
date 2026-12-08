package apps

import (
	"context"
	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/chromedp"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPlaylistTitlesBrowser(t *testing.T) {
	if testing.Short() || os.Getenv("CHROME_PATH") == "" {
		t.Skip("requires Chrome")
	}
	source, err := os.ReadFile("examples/video-playlists.html")
	if err != nil {
		t.Fatal(err)
	}
	bridge, err := os.ReadFile("static/media.js")
	if err != nil {
		t.Fatal(err)
	}
	css, err := os.ReadFile("../../internal/app/html/mu.css")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/mu.css":
			w.Header().Set("Content-Type", "text/css")
			w.Write(css)
		case "/video":
			w.Write([]byte(`<p>Playback fixture</p>`))
		case "/app":
			w.Write([]byte(`<script>window.mu={store:{get:async()=>JSON.stringify([{id:'list',name:'Listening',videos:[{id:'abcdefghijk',title:'It&#39;s &quot;first&quot; &amp; safe',channel:'A &amp; B'},{id:'zzzzzzzzzzz',title:'Second &lt;img src=x onerror=alert(1)&gt;'}]}]),set:async()=>{}},media:{play:(id,options)=>parent.mediaRequest('media.play',{id,...options},null,1)}};</script>`))
			w.Write(source)
		default:
			w.Write([]byte(`<meta name="viewport" content="width=device-width,initial-scale=1"><link rel="stylesheet" href="/mu.css"><iframe id="app" src="/app" title="Playlist"></iframe><script>var pageCSRF='test',csrf=()=>pageCSRF,reply=()=>{},frame=document.getElementById('app');` + string(bridge) + `</script>`))
		}
	}))
	defer srv.Close()
	alloc, stop := chromedp.NewExecAllocator(context.Background(), append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(os.Getenv("CHROME_PATH")), chromedp.Flag("no-sandbox", true))...)
	defer stop()
	ctx, cancel := chromedp.NewContext(alloc)
	defer cancel()
	ctx, timeout := context.WithTimeout(ctx, 30*time.Second)
	defer timeout()
	for _, width := range []int64{390, 1440} {
		for _, audio := range []bool{false, true} {
			if err := chromedp.Run(ctx, emulation.SetDeviceMetricsOverride(width, 900, 1, width < 600), chromedp.Navigate(srv.URL), chromedp.Poll(`document.querySelector('#app').contentDocument.querySelector('#saved h3')!==null`, nil)); err != nil {
				t.Fatal(err)
			}
			var title string
			if err := chromedp.Run(ctx, chromedp.Evaluate(`document.querySelector('#app').contentDocument.querySelector('#saved h3').textContent`, &title)); err != nil {
				t.Fatal(err)
			}
			if title != `It's "first" & safe` {
				t.Fatalf("undecoded listing: %s", title)
			}
			index := "0"
			if audio {
				index = "1"
			}
			if err := chromedp.Run(ctx, chromedp.Evaluate(`document.querySelector('#app').contentDocument.querySelectorAll('#saved .video .row button')[`+index+`].click()`, nil), chromedp.WaitVisible(".app-media-title", chromedp.ByQuery)); err != nil {
				t.Fatal(err)
			}
			if err := chromedp.Run(ctx, chromedp.Evaluate(`document.querySelector('.app-media-title').textContent`, &title)); err != nil {
				t.Fatal(err)
			}
			if title != `It's "first" & safe` {
				t.Fatal(title)
			}
			if err := chromedp.Run(ctx, chromedp.Click(".app-media-player .form-actions button:nth-child(2)", chromedp.ByQuery), chromedp.Evaluate(`document.querySelector('.app-media-title').textContent`, &title)); err != nil {
				t.Fatal(err)
			}
			if title != `Second <img src=x onerror=alert(1)>` {
				t.Fatal(title)
			}
			var safe bool
			if err := chromedp.Run(ctx, chromedp.Evaluate(`document.querySelector('.app-media-title').children.length===0 && document.documentElement.scrollWidth<=innerWidth`, &safe)); err != nil {
				t.Fatal(err)
			}
			if !safe {
				t.Fatal("title rendered markup or overflowed")
			}
			if dir := os.Getenv("UI_SCREENSHOTS"); dir != "" {
				os.MkdirAll(dir, 0700)
				var image []byte
				if err := chromedp.Run(ctx, chromedp.CaptureScreenshot(&image)); err != nil {
					t.Fatal(err)
				}
				name := "watch"
				if audio {
					name = "listen"
				}
				if width == 390 {
					name += "-mobile"
				}
				if err := os.WriteFile(filepath.Join(dir, name+".png"), image, 0600); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}
