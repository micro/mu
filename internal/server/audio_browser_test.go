package server

import (
	"context"
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/service/audio"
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
		case r.URL.Path == "/audio", strings.HasPrefix(r.URL.Path, "/audio/play/"):
			audio.Handler(w, r)
		default:
			app.Serve().ServeHTTP(w, r)
		}
	}))
	defer srv.Close()
	capture := make([]byte, 44+48000*2*2)
	copy(capture, "RIFF")
	binary.LittleEndian.PutUint32(capture[4:], uint32(len(capture)-8))
	copy(capture[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(capture[16:], 16)
	binary.LittleEndian.PutUint16(capture[20:], 1)
	binary.LittleEndian.PutUint16(capture[22:], 1)
	binary.LittleEndian.PutUint32(capture[24:], 48000)
	binary.LittleEndian.PutUint32(capture[28:], 96000)
	binary.LittleEndian.PutUint16(capture[32:], 2)
	binary.LittleEndian.PutUint16(capture[34:], 16)
	copy(capture[36:], "data")
	binary.LittleEndian.PutUint32(capture[40:], uint32(len(capture)-44))
	for i := 44; i < len(capture); i += 2 {
		binary.LittleEndian.PutUint16(capture[i:], uint16((i/2)%128*128))
	}
	capturePath := t.TempDir() + "/capture.wav"
	if err := os.WriteFile(capturePath, capture, 0600); err != nil {
		t.Fatal(err)
	}
	alloc, closeAlloc := chromedp.NewExecAllocator(context.Background(), append(chromedp.DefaultExecAllocatorOptions[:],
		chromedp.ExecPath(chrome), chromedp.Flag("no-sandbox", true), chromedp.Flag("use-fake-device-for-media-stream", true),
		chromedp.Flag("use-fake-ui-for-media-stream", true), chromedp.Flag("use-file-for-fake-audio-capture", capturePath))...)
	defer closeAlloc()
	ctx, closeBrowser := chromedp.NewContext(alloc)
	defer closeBrowser()
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	if err := chromedp.Run(ctx,
		emulation.SetDeviceMetricsOverride(350, 800, 1, false),
		chromedp.Navigate(srv.URL+"/audio/new"),
		chromedp.WaitVisible("[data-audio-start]", chromedp.ByQuery),
		chromedp.SetValue("[data-audio-name]", "Browser recording", chromedp.ByQuery),
		chromedp.Click("[data-audio-start]", chromedp.ByQuery),
		chromedp.WaitVisible("[data-audio-stop]", chromedp.ByQuery),
		chromedp.Sleep(1200*time.Millisecond),
		chromedp.Click("[data-audio-stop]", chromedp.ByQuery),
		chromedp.WaitVisible("[data-audio-preview]", chromedp.ByQuery),
		chromedp.WaitVisible("[data-audio-save]", chromedp.ByQuery),
		chromedp.Click("[data-audio-save]", chromedp.ByQuery),
		chromedp.WaitVisible("audio[src^='/audio/play/']", chromedp.ByQuery),
	); err != nil {
		t.Fatal(err)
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
