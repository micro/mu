package server

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"mu/home"
	"mu/internal/api"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/service/apps"
	host402 "mu/x402"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
)

// Uses a small app with the same storage path as Shopping List, so the browser
// test doesn't depend on downloading the catalogue or configuring a model.
func testKeepExistingAppOnHome(t *testing.T) {
	const owner, member, other = "home-test-author", "home-test-member", "home-test-other"
	for _, id := range []string{owner, member, other} {
		auth.SetAccountForTest(&auth.Account{ID: id, Name: id, Approved: true})
		defer auth.RemoveAccountForTest(id)
	}
	for i := range 8 {
		name, slug := fmt.Sprintf("Example %d", i), fmt.Sprintf("home-example-%d", i)
		if _, err := apps.CreateApp(member, name, slug, "", "", "<p>Example</p>", "", 0, false); err != nil {
			t.Fatal(err)
		}
	}
	// Use a test-only message to exercise app storage without asking CDP to
	// find elements inside an opaque iframe. Chrome can keep that iframe in
	// another renderer process, where a parent DOM query cannot find it.
	const fixture = `<!doctype html><html><head><title>Shopping List</title></head>
<body><header><div class="eyebrow">Everyday</div><h1>Shopping List</h1><button>New list</button></header><h2>Groceries</h2><p id="list"></p><script>
window.addEventListener('load', () => {
  const visible = selector => getComputedStyle(document.querySelector(selector)).display !== 'none';
  parent.postMessage({titleLayout: ['h1','.eyebrow','button','h2'].map(visible).join(',')}, '*');
});
const list = document.querySelector('#list');
function render() {
  list.textContent = localStorage.getItem('list') || 'Empty';
  parent.postMessage({homeShortcutTestValue: list.textContent}, '*');
}
window.addEventListener('message', event => {
  if (event.source !== parent || event.data?.homeShortcutTestCommand !== 'write') return;
  localStorage.setItem('list', event.data.value);
  render();
});
render();
</script></body></html>`
	const observeFixture = `
if (window === top) {
  window.__muHomeTestValue = null;
  window.addEventListener('message', event => {
    const frame = document.querySelector('#app-frame');
    if (frame && event.source === frame.contentWindow && event.data?.titleLayout) window.__titleLayout=event.data.titleLayout;
    const value = event.data?.homeShortcutTestValue;
    if (frame && event.source === frame.contentWindow && typeof value === 'string') {
      window.__muHomeTestValue = value;
    }
  });
}
`
	a, err := apps.CreateApp(owner, "Shopping List", "home-shopping-list", "", "", fixture, "", 0, true)
	if err != nil {
		t.Fatal(err)
	}
	path := "/apps/" + a.Slug
	writes := make(chan int, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w, done := app.TimeRequest(w, r)
		defer done()
		switch r.URL.Path {
		case "/session":
			host402.SessionHandler(w, api.CredentialRequest(r))
		case "/home":
			home.Handler(w, r)
		case "/mu.js", "/mu.css":
			http.ServeFile(w, r, filepath.Join("../app/html", filepath.Base(r.URL.Path)))
		case path + "/sdk/store":
			result := httptest.NewRecorder()
			apps.Handler(result, r)
			for key, values := range result.Header() {
				w.Header()[key] = values
			}
			w.WriteHeader(result.Code)
			_, _ = w.Write(result.Body.Bytes())
			writes <- result.Code
		default:
			apps.Handler(w, r)
		}
	}))
	defer srv.Close()
	for _, key := range []string{"PUBLIC_URL", "MU_DOMAIN", "APP_URL"} {
		t.Setenv(key, "localhost")
	}
	browser := func(id string, width int64, entry string) context.Context {
		t.Helper()
		session, err := auth.CreateSession(id)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { auth.EndSession(session.Token) })
		opts := append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(os.Getenv("CHROME_PATH")), chromedp.Flag("no-sandbox", true))
		alloc, cancel := chromedp.NewExecAllocator(context.Background(), opts...)
		t.Cleanup(cancel)
		root, stop := chromedp.NewContext(alloc)
		t.Cleanup(stop)
		ctx, timeout := context.WithTimeout(root, 25*time.Second)
		t.Cleanup(timeout)
		if err := chromedp.Run(ctx, network.SetCookie("session", session.Token).WithURL(srv.URL),
			emulation.SetDeviceMetricsOverride(width, 900, 1, width < 700),
			chromedp.ActionFunc(func(ctx context.Context) error {
				_, err := page.AddScriptToEvaluateOnNewDocument(observeFixture).Do(ctx)
				return err
			}),
			chromedp.Navigate(srv.URL+entry),
		); err != nil {
			t.Fatal(err)
		}
		return ctx
	}
	listIs := func(ctx context.Context, want string) {
		t.Helper()
		// Custom apps retain their own heading and eyebrow. Only managed XYZ apps opt in to title suppression.
		expr := fmt.Sprintf("window.__muHomeTestValue === %q && window.__titleLayout === 'true,true,true,true' && document.querySelector('.app-home-bar .record-title')?.textContent === 'Shopping List' && document.documentElement.scrollWidth <= innerWidth", want)
		if err := chromedp.Run(ctx, chromedp.Poll(expr, nil, chromedp.WithPollingTimeout(5*time.Second))); err != nil {
			var state string
			_ = chromedp.Run(ctx, chromedp.Evaluate(`JSON.stringify([location.pathname, document.querySelector('#app-frame')?.getAttribute('src'), window.__muHomeTestValue,window.__titleLayout,document.querySelector(".app-home-bar .record-title")?.textContent,document.documentElement.scrollWidth,innerWidth])`, &state))
			t.Fatalf("waiting for list %q: %v; page and app state: %s", want, err, state)
		}
	}
	phone := browser(member, 390, path)
	var spaced bool
	if err := chromedp.Run(phone, chromedp.Evaluate(`(() => {
		const notice = document.querySelector('#app-agent-access');
		const style = getComputedStyle(notice);
		return parseFloat(style.paddingTop) > 0 && parseFloat(style.paddingLeft) > 0;
	})()`, &spaced)); err != nil || !spaced {
		t.Fatalf("permissions notice needs padding: %v", err)
	}
	listIs(phone, "Empty")
	if err := chromedp.Run(phone, chromedp.Evaluate(`document.querySelector('#app-frame').contentWindow.postMessage({homeShortcutTestCommand: 'write', value: 'milk'}, '*')`, nil)); err != nil {
		t.Fatalf("requesting fixture save: %v", err)
	}
	listIs(phone, "milk")
	select {
	case code := <-writes:
		if code != 200 {
			t.Fatalf("saving list: status %d", code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("app didn't save")
	}
	step, stop := context.WithTimeout(phone, 5*time.Second)
	err = chromedp.Run(step, chromedp.Click(`button[value="add"]`, chromedp.ByQuery), chromedp.WaitVisible(`button[value="remove"]`, chromedp.ByQuery))
	stop()
	if err != nil {
		var state string
		_ = chromedp.Run(phone, chromedp.Evaluate(`location.pathname + " " + document.body.innerText`, &state))
		t.Fatalf("adding to Home: %v; %s", err, state)
	}
 // A public app can appear as a starter suggestion on any empty Home.
 // Only the explicit pin marker belongs to the member who saved it.
	tile := fmt.Sprintf(`#home-apps a[data-home-saved-app][href=%q]`, path)
	visitor := browser(other, 1440, "/home")
	var exists bool
	if err := chromedp.Run(visitor, chromedp.Evaluate(fmt.Sprintf(`!!document.querySelector(%q)`, tile), &exists)); err != nil || exists {
		t.Fatalf("another account received the shortcut: %v (%v)", exists, err)
	}
	if err := chromedp.Run(visitor, chromedp.Navigate(srv.URL+path)); err != nil {
		t.Fatal(err)
	}
	listIs(visitor, "Empty")
	laptop := browser(member, 1440, "/home")
	var first string
	if err := chromedp.Run(laptop, chromedp.Evaluate(`document.querySelector('#home-apps [data-home-app]').getAttribute('href')`, &first)); err != nil || first != path {
		t.Fatalf("first app was %q, wanted %q: %v", first, path, err)
	}
	// Adding enough pins to exceed a phone's two-row preview must still
	// leave each explicit pin visible on the same account.
	if err := chromedp.Run(phone,
		chromedp.Evaluate(`(async () => {
			const token = document.querySelector('.app-home-bar input[name="_csrf"]').value;
			for (let i = 0; i < 6; i++) {
				const response = await fetch('/apps/home-example-' + i + '/home', {
					method: 'POST',
					body: new URLSearchParams({shortcut: 'add', _csrf: token}),
				});
				if (!response.ok) throw new Error('pin failed');
			}
		})().then(() => { window.__extraPins = 'done'; }, error => { window.__extraPins = error.message; })`, nil),
		chromedp.Poll(`window.__extraPins === 'done'`, nil),
		chromedp.Navigate(srv.URL+"/home"),
		chromedp.WaitVisible(tile, chromedp.ByQuery),
	); err != nil {
		t.Fatalf("explicit pins must remain visible beyond the phone grid: %v", err)
	}
	if _, err := chromedp.RunResponse(laptop, chromedp.Click(tile, chromedp.ByQuery)); err != nil {
		t.Fatal(err)
	}
	listIs(laptop, "milk")
	if _, err := chromedp.RunResponse(laptop, chromedp.Click(`button[value="remove"]`, chromedp.ByQuery)); err != nil {
		t.Fatal(err)
	}
	listIs(laptop, "milk")
	if err := chromedp.Run(laptop, chromedp.Navigate(srv.URL+"/home"), chromedp.Evaluate(fmt.Sprintf(`!!document.querySelector(%q)`, tile), &exists)); err != nil || exists {
		t.Fatalf("shortcut persisted after removal: %v (%v)", exists, err)
	}
}
