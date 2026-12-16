package studio

import (
	"context"
	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/chromedp"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/service/apps"
	"mu/service/chat"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func projectFixture(t *testing.T) (*apps.App, string) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("MU_DOMAIN", "")
	const owner = "test-creator"
	auth.SetAccountForTest(&auth.Account{ID: owner, Name: "A creator", Approved: true})
	t.Cleanup(func() { auth.RemoveAccountForTest(owner) })
	sess, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { auth.EndSession(sess.Token) })
	a, err := apps.CreateApp(owner, "First game", "first-game", "Game", "", "<h1>Test</h1>", "", 0, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { apps.DeleteApp(a.Slug) })
	return a, sess.Token
}
func TestFeedbackAccess(t *testing.T) {
	a, token := projectFixture(t)
	if apps.ChangeFeedback("someone", a.Slug, "", "Can I?") == nil {
		t.Fatal("foreign app")
	}
	r := httptest.NewRequest("POST", "http://example.com"+feedbackURL, nil)
	r.Header.Set("Origin", "http://example.com")
	r.AddCookie(&http.Cookie{Name: "session", Value: token})
	w := httptest.NewRecorder()
	Handler(w, r)
	if w.Code != 403 {
		t.Fatal("missing CSRF token accepted", w.Code)
	}
	if err := apps.ChangeFeedback(a.AuthorID, a.Slug, "", "Test <script>unsafe</script>"); err != nil {
		t.Fatal(err)
	}
	id := a.Feedback.ID
	if apps.ChangeFeedback(a.AuthorID, a.Slug, "", "Duplicate") == nil || apps.ChangeFeedback(a.AuthorID, a.Slug, "wrong", "") == nil {
		t.Fatal("stale form accepted")
	}
	get := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		Handler(w, httptest.NewRequest("GET", feedbackURL+"&project="+id, nil))
		return w
	}
	w = get()
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Test &lt;script&gt;") || strings.Contains(w.Body.String(), "id=\"chat-form\"") {
		t.Fatal("incorrect guest thread")
	}
	if err := apps.ChangeFeedback(a.AuthorID, a.Slug, id, ""); err != nil || get().Code != 404 {
		t.Fatal("request still visible")
	}
	if err := apps.ChangeFeedback(a.AuthorID, a.Slug, "", "Another question"); err != nil || a.Feedback.ID == id {
		t.Fatal("conversation reused")
	}
	if _, err := apps.UpdateApp(a.Slug, "", "", "", "", "", 1); err != nil || a.Feedback != nil || apps.ChangeFeedback(a.AuthorID, a.Slug, "", "Paid") == nil {
		t.Fatal("paid app visible")
	}
}

func TestFeedbackBrowser(t *testing.T) {
	chrome := os.Getenv("CHROME_PATH")
	if chrome == "" || testing.Short() {
		t.Skip("requires CHROME_PATH")
	}
	a, token := projectFixture(t)
	assets := app.Serve()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.AddCookie(&http.Cookie{Name: "session", Value: token})
		switch r.URL.Path {
		case "/session":
			app.RespondJSON(w, map[string]string{"account": a.AuthorID})
		case "/studio":
			Handler(w, r)
		case "/chat":
			chat.Handler(w, r)
		case "/mu.css", "/mu.js":
			assets.ServeHTTP(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	alloc, stop := chromedp.NewExecAllocator(context.Background(), append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(chrome), chromedp.NoSandbox)...)
	defer stop()
	ctx, closeBrowser := chromedp.NewContext(alloc)
	defer closeBrowser()
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var ok bool
	if err := chromedp.Run(ctx, emulation.SetDeviceMetricsOverride(360, 800, 1, true),
		chromedp.Navigate(srv.URL+feedbackURL+"&app="+a.Slug),
		chromedp.SendKeys("textarea[name=question]", "Can you play?", chromedp.ByQuery),
		chromedp.Click("form[action*=feedback] button[type=submit]", chromedp.ByQuery),
		chromedp.Click("article h3 a", chromedp.ByQuery),
		chromedp.WaitVisible("#chat-users a", chromedp.ByQuery),
		chromedp.SendKeys("#prompt", "Yes, on my phone", chromedp.ByQuery),
		chromedp.Click("#chat-form button", chromedp.ByQuery),
		chromedp.Poll(`document.querySelector("#messages").textContent.includes("Yes, on my phone")`, nil),
		chromedp.Evaluate(`document.documentElement.scrollWidth<=innerWidth && document.querySelector('#chat-form button').getBoundingClientRect().bottom<=innerHeight`, &ok)); err != nil || !ok {
		t.Fatal("mobile discussion", err, ok)
	}
	w := httptest.NewRecorder()
	Handler(w, httptest.NewRequest("GET", feedbackURL+"&project="+a.Feedback.ID, nil))
	if !strings.Contains(w.Body.String(), "Yes, on my phone") {
		t.Fatal("missing public reply")
	}
}
