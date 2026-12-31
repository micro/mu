package apps

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/data"
	"mu/internal/origin"
)

const previewPath = "/apps/preview/"
const previewDir = "app-previews/"
const previewTTL = 24 * time.Hour
const maxPreviews = 256

type PreviewRequest struct {
	Name string `json:"name" required:"true" description:"App name"`
	HTML string `json:"html" required:"true" description:"Complete self-contained HTML up to 256 KiB"`
}
type PreviewResponse struct {
	URL       string `json:"url"`
	ExpiresAt string `json:"expires_at"`
}
type temporaryApp struct {
	PreviewRequest
	Expires time.Time
}

// Keep guest code out of the app catalogue, backups of owned apps and search.
// Bound total storage even for callers outside the HTTP guest rate limiter.
var previewMu sync.Mutex

func expirePreview(key string, at time.Time) {
	remove := func() { _ = data.DeleteFile(key) }
	if delay := time.Until(at); delay > 0 {
		time.AfterFunc(delay, remove)
	} else {
		remove()
	}
}

func restorePreviewExpiry() {
	ids, err := data.ListKeys(previewDir)
	if err != nil {
		app.Log("apps", "Could not restore preview expiry: %v", err)
		return
	}
	for _, id := range ids {
		var p temporaryApp
		if data.LoadJSON(previewDir+id, &p) == nil {
			expirePreview(previewDir+id, p.Expires)
		}
	}
}

// Preview serves supplied code only. It never queues a Studio build.
func (Server) Preview(ctx context.Context, req *PreviewRequest, rsp *PreviewResponse) error {
	name := strings.TrimSpace(req.Name)
	if name == "" || len(name) > 120 || len(req.HTML) > MaxHTMLSize || strings.TrimSpace(req.HTML) == "" {
		return errors.New("provide a name up to 120 bytes and HTML up to 256 KiB")
	}
	if err := checkAppSafety(name, req.HTML); err != nil {
		return err
	}
	if issues := runtimeIssues(req.HTML); len(issues) > 0 {
		return fmt.Errorf("app cannot run: %s", strings.Join(issues, "; "))
	}
	previewMu.Lock()
	defer previewMu.Unlock()
	ids, err := data.ListKeys(previewDir)
	if err != nil || len(ids) >= maxPreviews {
		return errors.New("preview storage unavailable, try again later")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	id := uuid.NewString()
	p := temporaryApp{PreviewRequest{name, req.HTML}, time.Now().UTC().Add(previewTTL)}
	body, err := json.Marshal(p)
	if err != nil {
		return err
	}
	if err = data.SaveFile(previewDir+id, string(body)); err != nil {
		return errors.New("could not save preview")
	}
	expirePreview(previewDir+id, p.Expires)
	rsp.URL = origin.Self() + previewPath + id
	rsp.ExpiresAt = p.Expires.Format(time.RFC3339)
	return nil
}

func servePreview(w http.ResponseWriter, r *http.Request, id string) {
	h := w.Header()
	h.Set("Cache-Control", "private, no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Robots-Tag", "noindex, nofollow, noarchive")
	parsed, err := uuid.Parse(id)
	if err != nil || parsed.String() != id {
		http.NotFound(w, r)
		return
	}
	var p temporaryApp
	if data.LoadJSON(previewDir+id, &p) != nil || !time.Now().Before(p.Expires) {
		http.Error(w, "Preview expired or unavailable.", http.StatusGone)
		return
	}
	path := previewPath + id
	_, acc := auth.TrySession(r)
	switch r.Method {
	case http.MethodPost:
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		if acc == nil || r.ParseForm() != nil || !auth.StrictCSRF(r) {
			http.Error(w, "Sign in and reload the preview.", 403)
			return
		}
		if err := auth.CheckPostRate(acc.ID); err != nil {
			http.Error(w, err.Error(), 429)
			return
		}
		slug := slugify(p.Name)
		if len(slug) < 3 {
			slug = "app-" + id
		}
		a, err := CreateApp(acc.ID, p.Name, slug, "", "", p.HTML, "", 0, false)
		if err != nil {
			http.Error(w, "Could not save this app.", 422)
			return
		}
		http.Redirect(w, r, "/apps/"+a.Slug, http.StatusSeeOther)
		return
	case http.MethodGet, http.MethodHead:
	default:
		app.MethodNotAllowed(w, r)
		return
	}
	action := `<a class="btn" href="/signup?redirect=` + url.QueryEscape(path) + `">Keep this app</a> <a href="/login?redirect=` + url.QueryEscape(path) + `">Sign in</a>`
	if acc != nil {
		action = `<form method="post" action="` + path + `">` + app.CSRFField(auth.CSRFToken(r)) + `<button type="submit">Keep this app</button></form>`
	}
	// No app bridge, third-party assets, or shell message handlers. Only the
	// opaque child may run the submitted code. Restrict child navigation too.
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'self' 'unsafe-inline'; script-src 'unsafe-inline'; frame-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'; img-src data:")
	child := `<!doctype html><meta http-equiv="Content-Security-Policy" content="default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data:; base-uri 'none'; form-action 'none'">` + p.HTML
	name := html.EscapeString(p.Name)
	fmt.Fprint(w, `<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>`+name+` · Micro</title><link rel="stylesheet" href="/mu.css"></head><body><main class="page-stack" style="padding:16px"><header class="form-actions"><strong>`+name+`</strong>`+action+`</header><small>Unlisted preview until `+p.Expires.Format("2 Jan 15:04 UTC")+`. Anyone with this link can save a private copy. Avoid entering sensitive information.</small><iframe title="App preview" style="border:0;width:100%;height:75dvh" sandbox="allow-scripts" srcdoc="`+html.EscapeString(child)+`"></iframe></main></body></html>`)
}
