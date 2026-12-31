package apps

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"mu/internal/auth"
	"mu/internal/data"
)

func makePreview(t *testing.T) string {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	var rsp PreviewResponse
	if err := (Server{}).Preview(context.Background(), &PreviewRequest{"Demo <test>", `<h1>Demo</h1><script>parent.postMessage(typeof window.mu,"*")</script>`}, &rsp); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(rsp.URL)
	if err != nil {
		t.Fatal(err)
	}
	at, err := time.Parse(time.RFC3339, rsp.ExpiresAt)
	if err != nil || time.Until(at) < previewTTL-2*time.Second {
		t.Fatal(rsp)
	}
	return u.Path
}

func TestPreviewLifecycle(t *testing.T) {
	path := makePreview(t)
	call := func(method, token string, csrf bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		if token != "" {
			r.AddCookie(&http.Cookie{Name: "session", Value: token})
		}
		if csrf {
			r.Header.Set("X-CSRF-Token", auth.CSRFToken(r))
		}
		w := httptest.NewRecorder()
		Handler(w, r)
		return w
	}
	w := call("GET", "", false)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "/signup?redirect="+url.QueryEscape(path)) || strings.Contains(w.Body.String(), "<script>") || !strings.Contains(w.Body.String(), `sandbox="allow-scripts"`) {
		t.Fatal(w.Body.String())
	}
	if call("POST", "", false).Code != 403 {
		t.Fatal("guest saved")
	}
	for _, owner := range []string{"preview-one", "preview-two"} {
		auth.SetAccountForTest(&auth.Account{ID: owner, Name: owner})
		defer auth.RemoveAccountForTest(owner)
		sess, err := auth.CreateSession(owner)
		if err != nil {
			t.Fatal(err)
		}
		if call("POST", sess.Token, false).Code != 403 {
			t.Fatal("missing CSRF accepted")
		}
		w = call("POST", sess.Token, true)
		if w.Code != 303 {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
		slug := strings.TrimPrefix(w.Header().Get("Location"), "/apps/")
		a := GetApp(slug)
		if a == nil || a.AuthorID != owner || a.Public || a.Price != 0 || !strings.Contains(a.HTML, "<h1>Demo") {
			t.Fatal(a)
		}
		defer func() { mutex.Lock(); delete(apps, slug); mutex.Unlock() }()
	}
	key := previewDir + strings.TrimPrefix(path, previewPath)
	if err := data.SaveJSON(key, temporaryApp{Expires: time.Now().Add(-time.Minute)}); err != nil {
		t.Fatal(err)
	}
	if call("GET", "", false).Code != 410 || call("POST", "", false).Code != 410 {
		t.Fatal("expired preview accessible")
	}
	restorePreviewExpiry()
	if _, err := data.LoadFile(key); err == nil {
		t.Fatal("expired source retained")
	}
}

func TestGuestPreviewBrowser(t *testing.T) {
	if testing.Short() || os.Getenv("CHROME_PATH") == "" {
		t.Skip("requires Chrome")
	}
	path := makePreview(t)
	srv := httptest.NewServer(http.HandlerFunc(Handler))
	defer srv.Close()
	alloc, stop := chromedp.NewExecAllocator(context.Background(), append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(os.Getenv("CHROME_PATH")), chromedp.Flag("no-sandbox", true))...)
	defer stop()
	ctx, cancel := chromedp.NewContext(alloc)
	defer cancel()
	ctx, done := context.WithTimeout(ctx, 10*time.Second)
	defer done()
	if err := chromedp.Run(ctx, chromedp.Navigate(srv.URL+path), chromedp.Evaluate(`(()=>{window.addEventListener('message',e=>{window.result=e.origin+':'+e.data});const f=document.querySelector('iframe'); f.srcdoc=f.srcdoc+' '})()`, nil), chromedp.Poll(`window.result==='null:undefined'`, nil)); err != nil {
		t.Fatal(err)
	}
}
