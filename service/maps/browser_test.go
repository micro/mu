package maps

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
	"mu/internal/app"
	"mu/internal/auth"
)

func TestMapBrowser(t *testing.T) {
	if testing.Short() {
		t.Skip("browser UI test runs separately")
	}
	chrome := os.Getenv("CHROME_PATH")
	if chrome == "" {
		chrome, _ = exec.LookPath("chromium")
	}
	if chrome == "" {
		t.Skip("Chrome unavailable")
	}
	t.Setenv("OS_MAPS_KEY", "")
	t.Setenv("OS_API_KEY", "test-key")
	png, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+/aWQAAAAASUVORK5CYII=")
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/mu.css" || r.URL.Path == "/mu.js":
			http.ServeFile(w, r, "../../internal/app/html"+r.URL.Path)
		case strings.HasPrefix(r.URL.Path, "/maps/tiles/road/"):
			w.Header().Set("Content-Type", "image/png")
			w.Write(png)
		case strings.HasPrefix(r.URL.Path, "/maps/tiles/"):
			http.Error(w, "unavailable", http.StatusBadGateway)
		default:
			w.Write([]byte(app.ConsoleHTML("Maps", `<div class="maps-page page-stack">`+mapPane("world")+`</div>`, &auth.Account{ID: "test"}, "/maps")))
		}
	}))
	defer server.Close()
	alloc, stop := chromedp.NewExecAllocator(context.Background(), append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(chrome), chromedp.NoSandbox)...)
	defer stop()
	ctx, stop := chromedp.NewContext(alloc)
	defer stop()
	ctx, stop = context.WithTimeout(ctx, 40*time.Second)
	defer stop()
	if err := chromedp.Run(ctx, chromedp.ActionFunc(func(ctx context.Context) error {
		_, err := page.AddScriptToEvaluateOnNewDocument(`Object.defineProperty(navigator,'geolocation',{value:{getCurrentPosition:success=>success({coords:{latitude:51.5074,longitude:-0.1278}})}})`).Do(ctx)
		return err
	})); err != nil {
		t.Fatal(err)
	}
	var valid bool
	for _, width := range []int64{1440, 390} {
		if err := chromedp.Run(ctx,
			emulation.SetDeviceMetricsOverride(width, 900, 1, width < 700),
			chromedp.Navigate(server.URL+"/maps"),
			chromedp.Poll(`document.querySelectorAll('.map-tile[data-state="loaded"][data-fallback="true"]').length>0`, nil),
			chromedp.Evaluate(`(()=>{let m=document.querySelector('#map').getBoundingClientRect(),p=document.querySelector('.map-wrap').getBoundingClientRect();return Math.abs(m.width-p.width)<2 && m.height>=320 && document.documentElement.scrollWidth<=innerWidth && !document.querySelector('#map-where').textContent.includes('could not')})()`, &valid),
		); err != nil || !valid {
			t.Fatalf("map layout/fallback at %d: %v", width, err)
		}
		if dir := os.Getenv("UI_SCREENSHOTS"); dir != "" {
			var image []byte
			if err := chromedp.Run(ctx, chromedp.CaptureScreenshot(&image)); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(fmt.Sprintf("%s/maps-%d.png", dir, width), image, 0600); err != nil {
				t.Fatal(err)
			}
		}
		if err := chromedp.Run(ctx,
			chromedp.Click("#map-out", chromedp.ByID),
			chromedp.Poll(`document.querySelector('#map').dataset.viewZoom==='8' && !!document.querySelector('.map-tile[data-state="loaded"][data-fallback="true"]')`, nil),
			chromedp.Click("#map-here", chromedp.ByID),
			chromedp.Poll(`document.querySelector('#map').dataset.viewZoom==='14' && !!document.querySelector('.map-tile[data-state="loaded"][data-fallback="true"]')`, nil),
		); err != nil {
			t.Fatalf("zoom or locate at %d: %v", width, err)
		}
	}
	if err := chromedp.Run(ctx,
		chromedp.Navigate(server.URL+"/outside#lat=40&lon=-74&z=14"),
		chromedp.Poll(`document.querySelector('#map-where').textContent.includes('Map tiles could not be loaded')`, nil),
		chromedp.Evaluate(`!document.querySelector('.map-tile[data-fallback="true"]')`, &valid),
	); err != nil || !valid {
		t.Fatalf("world tiles outside Britain: %v", err)
	}
	if err := chromedp.Run(ctx,
		chromedp.Evaluate(`document.querySelector('#map').dispatchEvent(new CustomEvent('map-route',{detail:[{Lat:51.5074,Lon:-0.1278}]}))`, nil),
		chromedp.Poll(`!!document.querySelector('.map-tile[data-state="loaded"][data-fallback="true"]') && !document.querySelector('#map-where').textContent.includes('could not')`, nil),
	); err != nil {
		t.Fatalf("recovery after failed tiles: %v", err)
	}
}
