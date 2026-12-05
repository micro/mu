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

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/network"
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
	const fixture = `<!doctype html><html><head><title>Shopping List</title></head>
<body><label>Item <input id="item"></label><button id="save">Add</button><p id="list"></p>
<script>const item=document.querySelector('#item'),list=document.querySelector('#list');
function render(){list.textContent=localStorage.getItem('list')||'Empty'}
document.querySelector('#save').onclick=()=>{localStorage.setItem('list',item.value);render()};render();
</script></body></html>`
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
		if err := chromedp.Run(ctx, network.SetCookie("session", session.Token).WithURL(srv.URL), emulation.SetDeviceMetricsOverride(width, 900, 1, width < 700), chromedp.Navigate(srv.URL+entry)); err != nil {
			t.Fatal(err)
		}
		return ctx
	}
	frame := func(ctx context.Context) *cdp.Node {
		t.Helper()
		var nodes []*cdp.Node
		if err := chromedp.Run(ctx, chromedp.Nodes("#app-frame", &nodes, chromedp.ByQuery, chromedp.NodeReady)); err != nil || len(nodes) != 1 {
			t.Fatalf("can't find app iframe: %v", err)
		}
		return nodes[0]
	}
	listIs := func(ctx context.Context, want string) {
		t.Helper()
		var value string
		if err := chromedp.Run(ctx, chromedp.Text("#list", &value, chromedp.ByQuery, chromedp.FromNode(frame(ctx)))); err != nil || value != want {
			t.Fatalf("list=%q, wanted %q; error=%v", value, want, err)
		}
	}
	phone := browser(member, 390, path)
	f := frame(phone)
	if err := chromedp.Run(phone, chromedp.SendKeys("#item", "milk", chromedp.ByQuery, chromedp.FromNode(f)), chromedp.Click("#save", chromedp.ByQuery, chromedp.FromNode(f))); err != nil {
		t.Fatal(err)
	}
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
	tile := fmt.Sprintf(`#home-apps a[href=%q]`, path)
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
