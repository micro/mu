package apps

import (
	"context"
	"encoding/base64"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

func TestThemeIsSharedByHostedAndStandaloneApps(t *testing.T) {
	js := themeScript()
	if !strings.Contains(js, "window.mu.ui") || !strings.Contains(js, "mu-panel") || strings.Contains(js, "fetch(") {
		t.Fatal("theme must provide local UI primitives without account calls")
	}
	if themeShim(&App{}) != "<script>"+js+"</script>" {
		t.Fatal("hosted theme diverges")
	}
}

func TestAppThemeBrowser(t *testing.T) {
	chrome := os.Getenv("CHROME_PATH")
	if testing.Short() || chrome == "" {
		t.Skip("requires Chrome")
	}
	alloc, stop := chromedp.NewExecAllocator(context.Background(), append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(chrome), chromedp.NoSandbox)...)
	defer stop()
	ctx, cancel := chromedp.NewContext(alloc)
	defer cancel()
	ctx, timeout := context.WithTimeout(ctx, 25*time.Second)
	defer timeout()
	xyz := &App{Installation: &Installation{Catalog: defaultCatalogURL, Managed: true}}
	for _, tc := range []struct {
		name string
		app  *App
		attr string
		calm bool
	}{
		{"studio", &App{Slug: "build-sample"}, "", false},
		{"import", &App{Slug: "xyz-demo"}, "", false},
		{"catalogue", xyz, "", true},
		{"opt-in", &App{}, ` data-mu-theme="calm"`, true},
		{"opt-out", xyz, ` data-mu-theme="plain"`, false},
	} {
		doc := `<!doctype html><html` + tc.attr + `><head><script>window.mu={}</script>` + themeShim(tc.app) + `<style>.boost{width:76px;height:76px;border-radius:50%}.card{background:rgb(12,22,32)}</style></head><body><div class="card"><button class="boost">Boost</button></div></body></html>`
		var result []string
		err := chromedp.Run(ctx, chromedp.Navigate("data:text/html;base64,"+base64.StdEncoding.EncodeToString([]byte(doc))), chromedp.Evaluate(`(()=>{
 const read=()=>getComputedStyle(document.querySelector('.boost')).borderRadius+' '+getComputedStyle(document.querySelector('.card')).backgroundColor;
 const initial=read();mu.ui.theme('calm');const calm=read();mu.ui.theme('plain');return [initial,calm,read()]
 })()`, &result))
		const plain = "50% rgb(12, 22, 32)"
		const calm = "14px rgb(255, 255, 255)"
		want := plain
		if tc.calm {
			want = calm
		}
		if err != nil || len(result) != 3 || result[0] != want || result[1] != calm || result[2] != plain {
			t.Fatalf("%s: %v %v", tc.name, result, err)
		}
	}
}
