package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
	"mu/internal/api"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/service/audio"
	host402 "mu/x402"
)

func TestAudioBrowser(t *testing.T) {
	chrome := os.Getenv("CHROME_PATH")
	if testing.Short() || chrome == "" {
		t.Skip("requires Chrome")
	}
	t.Setenv("HOME", t.TempDir())
	const owner = "audio-browser-owner"
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true})
	defer auth.RemoveAccountForTest(owner)
	session, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	defer auth.EndSession(session.Token)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
		setSecurityHeaders(w)
		switch {
		case r.URL.Path == "/audio", r.URL.Path == "/audio/new", strings.HasPrefix(r.URL.Path, "/audio/play/"):
			audio.Handler(w, r)
		case r.URL.Path == "/session":
			host402.SessionHandler(w, api.CredentialRequest(r))
		default:
			app.Serve().ServeHTTP(w, r)
		}
	}))
	defer srv.Close()
	alloc, closeAlloc := chromedp.NewExecAllocator(context.Background(), append(chromedp.DefaultExecAllocatorOptions[:],
		chromedp.ExecPath(chrome), chromedp.Flag("no-sandbox", true), chromedp.Flag("use-fake-device-for-media-stream", true),
		chromedp.Flag("use-fake-ui-for-media-stream", true))...)
	defer closeAlloc()
	ctx, closeBrowser := chromedp.NewContext(alloc)
	defer closeBrowser()
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	const fakeMicrophone = `navigator.mediaDevices.getUserMedia=async()=>{
 const context=new AudioContext();const source=context.createOscillator();const output=context.createMediaStreamDestination();
 source.connect(output);source.start();await context.resume();return output.stream;
};`
	if err := chromedp.Run(ctx, chromedp.ActionFunc(func(ctx context.Context) error {
		_, err := page.AddScriptToEvaluateOnNewDocument(fakeMicrophone).Do(ctx)
		return err
	}),
		emulation.SetDeviceMetricsOverride(350, 800, 1, false),
		chromedp.Navigate(srv.URL+"/audio/new"),
		chromedp.WaitVisible("[data-audio-start]", chromedp.ByQuery),
		chromedp.SetValue("[data-audio-name]", "Browser recording", chromedp.ByQuery),
		chromedp.Click("[data-audio-start]", chromedp.ByQuery),
		chromedp.WaitVisible("[data-audio-stop]", chromedp.ByQuery),
		chromedp.Sleep(1500*time.Millisecond),
		chromedp.Click("[data-audio-stop]", chromedp.ByQuery),
		chromedp.WaitVisible("[data-audio-preview]", chromedp.ByQuery),
		chromedp.WaitVisible("[data-audio-save]", chromedp.ByQuery),
		chromedp.Click("[data-audio-save]", chromedp.ByQuery),
		chromedp.WaitVisible("audio[src^='/audio/play/']", chromedp.ByQuery),
	); err != nil {
		var status, location string
		_ = chromedp.Run(ctx, chromedp.Text("[data-audio-status]", &status, chromedp.ByQuery), chromedp.Location(&location))
		t.Fatalf("audio browser flow at %s (%s): %v", location, status, err)
	}
	for _, width := range []int64{350, 1280} {
		var fits bool
		if err := chromedp.Run(ctx,
			emulation.SetDeviceMetricsOverride(width, 800, 1, false),
			chromedp.Evaluate(`document.documentElement.scrollWidth<=innerWidth && document.querySelector('audio[src^="/audio/play/"]').getBoundingClientRect().width<=innerWidth && document.body.textContent.includes("Browser recording")`, &fits),
		); err != nil || !fits {
			t.Fatalf("audio page overflow or missing recording at %d: %v", width, err)
		}
	}
	// The saved recording survives a full refresh and is playable from Files.
	var playback bool
	if err := chromedp.Run(ctx,
		chromedp.Reload(),
		chromedp.WaitVisible("audio[src^='/audio/play/']", chromedp.ByQuery),
		chromedp.Evaluate(`(async()=>{const a=document.querySelector('audio[src^="/audio/play/"]');await a.play();a.pause();return !a.error && a.readyState>=2})()`, &playback, func(p *runtime.EvaluateParams) *runtime.EvaluateParams {
			return p.WithAwaitPromise(true).WithUserGesture(true)
		}),
	); err != nil || !playback {
		t.Fatalf("recording did not play after refresh: %v", err)
	}
}
