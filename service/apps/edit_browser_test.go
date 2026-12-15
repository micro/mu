package apps

import (
	"context"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/chromedp"
	"mu/internal/app"
)

func TestAppEditBrowser(t *testing.T) {
	var calls atomic.Int32
	release := make(chan struct{})
	ctx, base := appBrowser(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-App-Editor") != "1" || r.Method != "POST" {
			t.Error("unexpected edit request")
		}
		if calls.Add(1) == 1 {
			key := editKey{"device-test", "learning-companion"}
			activeEdits.Store(key, "Attempt 2 of 3")
			defer activeEdits.Delete(key)
			select {
			case <-release:
			case <-r.Context().Done():
				return
			case <-time.After(12 * time.Second):
				t.Error("edit progress never appeared")
			}
			app.RespondError(w, 400, "Your saved version is unchanged.")
			return
		}
		app.RespondJSON(w, map[string]string{"name": "Orbit", "html": "<p>Updated game</p>"})
	})
	err := chromedp.Run(ctx,
		emulation.SetDeviceMetricsOverride(390, 850, 1, true),
		chromedp.Navigate(base+"/edit"),
		chromedp.WaitVisible("#instruction", chromedp.ByQuery),
		chromedp.Poll(`document.querySelector('#preview').src.endsWith('/apps/learning-companion?raw=1') && !document.querySelector('#preview').hasAttribute('srcdoc')`, nil),
		chromedp.Evaluate(`window.initialCode=document.querySelector('#code').value;document.querySelector('#code').value='draft';document.querySelector('#code').dispatchEvent(new Event('input'))`, nil),
		chromedp.Poll(`document.querySelector('#preview').srcdoc==='draft' && document.querySelector('#preview-title').textContent==='Unsaved preview'`, nil),
		chromedp.Evaluate(`document.querySelector('#code').value=window.initialCode;document.querySelector('#code').dispatchEvent(new Event('input'))`, nil),
		chromedp.Poll(`!document.querySelector('#preview').hasAttribute('srcdoc') && document.querySelector('#preview-title').textContent==='Preview'`, nil),
		chromedp.Evaluate(`window.originalCode=document.querySelector('#code').value;document.querySelector('#instruction').value='Add stars';document.querySelector('.ai-edit').requestSubmit()`, nil),
		chromedp.Poll(`document.querySelector('#code').disabled && document.querySelector('.ai-edit button').disabled`, nil),
		chromedp.Poll(`document.querySelector("[data-edit-status]").textContent.includes("Attempt 2 of 3")`, nil),
		chromedp.ActionFunc(func(context.Context) error { close(release); return nil }),
		chromedp.Poll(`document.querySelector('[data-edit-status]').textContent.includes('unchanged') && !document.querySelector('#code').disabled && document.querySelector('#code').value===window.originalCode && document.querySelector('#instruction').value==='Add stars'`, nil),
		chromedp.Evaluate(`document.querySelector('.ai-edit').requestSubmit()`, nil),
		chromedp.Poll(`document.querySelector('#code').value.includes('Updated game') && !document.querySelector('#preview').hasAttribute('srcdoc') && document.querySelector('#preview').src.endsWith('/apps/learning-companion?raw=1') && document.querySelector('#appName').value==='Orbit' && !document.querySelector('#instruction').value && document.querySelector('#code').value.includes('Updated game')`, nil),
		chromedp.Evaluate(`document.querySelector('#code').value='draft';document.querySelector('#instruction').value='Try again';document.querySelector('.ai-edit').requestSubmit()`, nil),
		chromedp.Poll(`document.querySelector('[data-edit-status]').textContent.includes('Save your code')`, nil))
	if err != nil || calls.Load() != 2 {
		t.Fatalf("inline edits: %v (%d calls)", err, calls.Load())
	}
}
