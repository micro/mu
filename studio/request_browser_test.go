package studio

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"mu/internal/app"
	"mu/internal/market"
)

func TestGuestCheckoutBrowser(t *testing.T) {
	chrome := os.Getenv("CHROME_PATH")
	if chrome == "" || testing.Short() {
		t.Skip("requires CHROME_PATH")
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("MU_DOMAIN", "micro.mu")
	t.Setenv("STRIPE_SECRET_KEY", "test")
	t.Setenv("STRIPE_WEBHOOK_SECRET", "test")
	old := market.Stripe
	defer func() { market.Stripe = old }()
	market.Stripe = func(ctx context.Context, m, path string, f url.Values, key, account string, out any) error {
		if f.Get("line_items[0][price_data][unit_amount]") != "9900" {
			t.Error("wrong amount")
		}
		return json.Unmarshal([]byte(`{"url":"https://checkout.stripe.test/guest","id":"cs_guest_browser"}`), out)
	}
	assets := app.Serve()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/studio":
			// Never navigate to a real payment provider.
			rec := httptest.NewRecorder()
			Handler(rec, r)
			if rec.Code == 303 && rec.Header().Get("Location") == "https://checkout.stripe.test/guest" {
				w.Write([]byte(`<p id="checkout">Checkout reached</p>`))
				return
			}
			for k, v := range rec.Header() {
				w.Header()[k] = v
			}
			w.WriteHeader(rec.Code)
			w.Write(rec.Body.Bytes())
		case "/mu.js", "/mu.css":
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
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := chromedp.Run(ctx, chromedp.Navigate(srv.URL+requestPath), chromedp.SendKeys("textarea[name=brief]", "A calculator", chromedp.ByQuery), chromedp.SendKeys("input[type=email]", "guest@example.com", chromedp.ByQuery), chromedp.Click("form[action*=request] button[type=submit]", chromedp.ByQuery), chromedp.WaitVisible("#checkout", chromedp.ByQuery)); err != nil {
		t.Fatal(err)
	}
}
