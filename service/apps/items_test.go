package apps

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/chromedp"
	"mu/internal/auth"
	"mu/internal/data"
)

func TestItemPayments(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a := deviceFixture(t)
	defer activeCatalogs.Delete(itemFile(a))
	const buyer = "reader-test"
	sessions := map[string]string{}
	for _, id := range []string{a.AuthorID, buyer} {
		auth.SetAccountForTest(&auth.Account{ID: id, Approved: true})
		defer auth.RemoveAccountForTest(id)
		s, e := auth.CreateSession(id)
		if e != nil {
			t.Fatal(e)
		}
		sessions[id] = s.Token
		defer auth.EndSession(s.Token)
	}
	call := func(id, path, body string, csrf bool, want int) string {
		method := "POST"
		if body == "" {
			method = "GET"
		}
		r := httptest.NewRequest(method, "/apps/"+a.Slug+path, strings.NewReader(body))
		r.AddCookie(&http.Cookie{Name: "session", Value: sessions[id]})
		if csrf {
			r.Header.Set("X-CSRF-Token", auth.CSRFToken(r))
		}
		if path == "/items" {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		w := httptest.NewRecorder()
		Handler(w, r)
		if w.Code != want {
			t.Fatalf("%s got %d want %d: %.160s", path, w.Code, want, w.Body.String())
		}
		return w.Body.String()
	}
	form := url.Values{"id": {a.ID}, "key": {"river"}, "title": {"River"}, "content": {"hidden river text"}, "price": {"5"}, "mode": {"once"}}
	call(buyer, "/items", form.Encode(), true, 404)
	call(a.AuthorID, "/items", form.Encode(), false, 403)
	call(a.AuthorID, "/items", form.Encode(), true, 303)
	for _, path := range []string{"?raw=1", ""} {
		if strings.Contains(call(buyer, path, "", false, 200), "hidden river text") {
			t.Fatal("public text leak")
		}
	}
	saved := ChargeItem
	defer func() { ChargeItem = saved }()
	charges := 0
	ChargeItem = func(user, owner, slug, id, key, request string, price int, confirm bool) (bool, error) {
		if user != buyer || owner != a.AuthorID || price != 5 || id != a.ID || key != "river" {
			t.Fatal("wrong scope")
		}
		if charges > 0 {
			return false, nil
		}
		if !confirm {
			return false, errors.New("payment required")
		}
		charges++
		return true, nil
	}
	const path = "/sdk/item"
	const payload = `{"key":"river"}`
	call(buyer, path, payload, false, 403)
	call(buyer, path, `{"key":"river","request":"extra"}`, true, 400)
	call(buyer, path, `{"key":"river","quote":"expired"}`, true, 409)
	body := call(buyer, path, payload, true, 200)
	var q struct{ Quote string }
	if json.Unmarshal([]byte(body), &q) != nil || q.Quote == "" || strings.Contains(body, "hidden river text") || charges != 0 {
		t.Fatal(body)
	}
	if !strings.Contains(call(a.AuthorID, path, payload, true, 200), "hidden river text") {
		t.Fatal("preview missing")
	}
	for _, b := range []string{`{"key":"river","quote":"` + q.Quote + `"}`, payload} {
		if !strings.Contains(call(buyer, path, b, true, 200), "hidden river text") {
			t.Fatal("paid text missing")
		}
	}
	if a.Earnings != 5 || a.priceLabel() != "Free with paid items" {
		t.Fatal("wrong sales or listing")
	}
	form.Set("revision", q.Quote)
	form.Set("paused", "on")
	call(a.AuthorID, "/items", form.Encode(), true, 303)
	call(buyer, path, payload, true, 404)
	if a.priceLabel() != "Free" {
		t.Fatal("paused listing")
	}
	if charges != 1 {
		t.Fatal(charges)
	}
}

func TestItemCheckoutBrowser(t *testing.T) {
	ctx, base := appBrowser(t, nil)
	a := GetApp("learning-companion")
	a.AuthorID = "article-seller"
	a.HTML = `<html><head></head><body><script>mu.pay.open('river').then(r=>{if(r.text==='Story')mu.pay.open('next')})</script></body></html>`
	if err := data.SaveJSON(itemFile(a), map[string]paidItem{"river": {Title: "The river", Price: 5, Content: "Story", Revision: "r1"}, "next": {Title: "The ocean", Price: 7, Revision: "r2"}}); err != nil {
		t.Fatal(err)
	}
	old := ChargeItem
	t.Cleanup(func() { ChargeItem = old })
	var count atomic.Int32
	ChargeItem = func(user, owner, slug, id, key, request string, price int, confirm bool) (bool, error) {
		if !confirm {
			return false, errors.New("unpaid")
		}
		count.Add(1)
		return true, nil
	}
	if err := chromedp.Run(ctx, chromedp.Navigate(base),
		chromedp.Poll(`document.querySelector('#app-permission-allow')?.textContent==='Pay 5 credits'`, nil, chromedp.WithPollingTimeout(3*time.Second)),
		chromedp.Click("#app-permission-allow", chromedp.ByQuery),
		chromedp.Poll(`document.querySelector('#app-permission-allow')?.textContent==='Pay 7 credits'`, nil, chromedp.WithPollingTimeout(3*time.Second)),
		chromedp.Click("#app-permission-cancel", chromedp.ByQuery)); err != nil {
		t.Fatal(err)
	}
	if count.Load() != 1 {
		t.Fatal("expected one confirmation", count.Load())
	}
}

func TestListingLabels(t *testing.T) {
	a := &App{ID: "label-app", AuthorID: "seller"}
	check := func(visibility, pricing string) {
		t.Helper()
		s := ListingLabels(a.visibilityLabel(), a.priceLabel())
		if !strings.Contains(s, ">"+visibility+"</span>") || !strings.Contains(s, ">"+pricing+"</span>") {
			t.Fatal(s)
		}
	}
	check("Private", "Free")
	a.Unlisted = true
	check("Unlisted", "Free")
	a.Unlisted = false
	a.Public = true
	check("Public", "Free")
	indexItems(a, map[string]paidItem{"river": {Price: 5}})
	defer activeCatalogs.Delete(itemFile(a))
	check("Public", "Free with paid items")
	a.Cents = 499
	check("Public", "Paid · $4.99 once")
	a.Cents = 0
	a.Price = 4
	check("Public", "Paid · 4 credits/hour")
}

func TestListingLabelsBrowser(t *testing.T) {
	ctx, base := appBrowser(t, nil)
	a := GetApp("learning-companion")
	a.Price = 1000
	a.Description = "Practise number bonds in a few minutes each day."
	for _, width := range []int64{320, 390, 768, 1440} {
		var ok bool
		if err := chromedp.Run(ctx, emulation.SetDeviceMetricsOverride(width, 900, 1, width < 600), chromedp.Navigate(strings.TrimSuffix(base, a.Slug)), chromedp.WaitVisible(".app-listing-head", chromedp.ByQuery), chromedp.Evaluate(`(()=>{
 const h=document.querySelector('.app-listing-head'),title=h.nextElementSibling.getBoundingClientRect(),labels=h.querySelector('.app-labels'),last=labels.lastElementChild;
 return labels.children.length===2&&Math.abs(h.getBoundingClientRect().right-last.getBoundingClientRect().right)<2&&labels.getBoundingClientRect().bottom<=title.top+1&&getComputedStyle(last).backgroundColor!=='rgba(0, 0, 0, 0)'&&document.documentElement.scrollWidth<=innerWidth+1})()`, &ok)); err != nil {
			t.Fatal(err)
		}
		if !ok {
			t.Errorf("label layout at %dpx", width)
		}
		if dir := os.Getenv("UI_SCREENSHOTS"); dir != "" {
			var shot []byte
			if err := chromedp.Run(ctx, chromedp.Screenshot(".app-directory-card", &shot, chromedp.ByQuery)); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(fmt.Sprintf("%s/listing-%d.png", dir, width), shot, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
}
