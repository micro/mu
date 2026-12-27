package browser

import (
	"context"
	"github.com/chromedp/chromedp"
	"os"
	"testing"
)

func TestPreviewBrowser(t *testing.T) {
	path := os.Getenv("CHROME_PATH")
	if path == "" || testing.Short() {
		t.Skip("needs test browser")
	}
	alloc, stop := chromedp.NewExecAllocator(context.Background(), append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(path), chromedp.NoSandbox)...)
	defer stop()
	ctx, cancel := chromedp.NewContext(alloc)
	defer cancel()
	if err := chromedp.Run(ctx); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		doc   string
		count int
	}{
		{"<html><body><canvas></canvas></body></html>", 0},
		{"<div style='width:600px'>Wide</div>", 1},
		{"<script>throw new Error('bad')</script>", 4},
	} {
		issues, e := preview(ctx, c.doc)
		if e != nil || len(issues) != c.count {
			t.Fatal(issues, e)
		}
	}
	const calculator = `<input><button id="calculate" type="button" onclick="document.querySelector('#result').textContent=2*document.querySelector('input').value">Go</button><output id="result"></output><script>parent.postMessage({passed:true,blank:false},"*")</script>`
	for _, tc := range []struct {
		expected string
		failures int
	}{{"6", 0}, {"7", 2}} {
		issues, err := preview(ctx, calculator, Calculation{Inputs: []string{"3"}, Expected: tc.expected})
		if err != nil || len(issues) != tc.failures {
			t.Fatal(issues, err)
		}
	}
}
