package apps

import (
	"context"
	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/chromedp"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mu/service/video"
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
	js, err := os.ReadFile("../../internal/app/html/mu.js")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/mu.css":
			w.Header().Set("Content-Type", "text/css")
			w.Write(css)
		case "/mu.js":
			w.Header().Set("Content-Type", "application/javascript")
			w.Write(js)
		case "/video":
			page := httptest.NewRecorder()
			video.Handler(page, r)
			html := strings.ReplaceAll(page.Body.String(), "https://www.youtube.com/iframe_api", "/youtube-fixture.js")
			html = strings.ReplaceAll(html, "https://www.youtube.com/embed/", "/youtube-fixture/")
			w.Write([]byte(html))
		case "/youtube-fixture.js":
			w.Header().Set("Content-Type", "application/javascript")
			w.Write([]byte(`window.YT = {Player: function(id, options) {
				window.finishTrack = () => options.events.onStateChange({data: 0});
				this.getPlayerState = () => 1;
				this.getCurrentTime = () => 1;
				this.getDuration = () => 30;
				setTimeout(options.events.onReady, 0);
			}}; window.onYouTubeIframeAPIReady();`))
		case "/video/thumb":
			w.Header().Set("Content-Type", "image/svg+xml")
			w.Write([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="320" height="180"><rect width="320" height="180" fill="#285f47"/></svg>`))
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
			if audio {
				if err := chromedp.Run(ctx,
					chromedp.Poll(`(() => {
						const player = document.querySelector('.app-media-player iframe');
						const cover = player?.contentDocument?.querySelector('#audioVis img');
						const controls = player?.contentDocument?.querySelector('#audioControls');
						return !!(cover?.naturalWidth && !controls?.hidden && player.contentWindow.finishTrack);
					})()`, nil),
					chromedp.Evaluate(`document.querySelector('.app-media-player iframe').contentWindow.finishTrack()`, nil),
				); err != nil {
					t.Fatal(err)
				}
			} else if err := chromedp.Run(ctx, chromedp.Click(".app-media-player .form-actions button:nth-child(2)", chromedp.ByQuery)); err != nil {
				t.Fatal(err)
			}
			if err := chromedp.Run(ctx,
				chromedp.Poll(`document.querySelector('.app-media-title').textContent.startsWith('Second')`, nil),
				chromedp.Evaluate(`document.querySelector('.app-media-title').textContent`, &title),
			); err != nil {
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
