package apps

import (
	"bytes"
	"embed"
	"fmt"
	"html"
	"net/http"
	"strings"

	"mu/internal/app"
	"mu/internal/auth"
)

//go:embed starters/*.json starters/LICENSE
var starterFiles embed.FS

// Keep the shelf curated and stable; request paths never select arbitrary files.
var starterSlugs = [...]string{"shopping-list", "pattern-play"}

const starterPath = "/apps/-/starter/"

func starterPackage(slug string) (CreateRequest, bool) {
	for _, known := range starterSlugs {
		if slug == known {
			data, err := starterFiles.ReadFile("starters/" + known + ".json")
			if err == nil {
				spec, err := readInstallation(bytes.NewReader(data))
				return spec, err == nil && spec.Slug == known
			}
			break
		}
	}
	return CreateRequest{}, false
}

func starterShelf() string {
	var b strings.Builder
	b.WriteString(`<section class="record-card"><h2>Starter apps</h2><p>Free apps from <a href="https://github.com/micro/xyz">Micro XYZ</a>, included with this server. Install a private copy on this server without a model or API key.</p><ul>`)
	for _, slug := range starterSlugs {
		if spec, ok := starterPackage(slug); ok {
			fmt.Fprintf(&b, `<li><a href="%s%s">%s</a> · %s</li>`, starterPath, slug, html.EscapeString(spec.Name), html.EscapeString(spec.Description))
		}
	}
	b.WriteString(`</ul></section>`)
	return b.String()
}

func starterHandler(w http.ResponseWriter, r *http.Request, slug string) {
	w.Header().Set("Cache-Control", "private, no-store")
	_, acc, err := auth.RequireAdmin(r)
	if err != nil {
		app.Forbidden(w, r, "Only the server operator can install a starter app")
		return
	}
	spec, ok := starterPackage(slug)
	if !ok {
		http.NotFound(w, r)
		return
	}
	switch r.Method {
	case http.MethodGet:
		auth.SetCSRFCookie(w, r)
		body := `<p>` + html.EscapeString(spec.Description) + `</p><p>Install a free, private copy owned by you on this server. It will open now and appear on Home. It won’t replace existing apps or copy anyone’s data.</p><form method="POST" action="` + starterPath + slug + `" class="form record-editor">` + app.CSRFField(auth.CSRFToken(r)) + `<div class="form-actions"><button type="submit">Install private copy</button></div></form>`
		app.Respond(w, r, app.Response{Title: spec.Name, HTML: app.EditorPage("/apps", "Apps", body)})
	case http.MethodPost:
		r.Body = http.MaxBytesReader(w, r.Body, 8192)
		if err := r.ParseForm(); err != nil {
			app.BadRequest(w, r, "Invalid app installation request")
			return
		}
		if !auth.StrictCSRF(r) {
			app.Forbidden(w, r, "Reload and try again")
			return
		}
		installPrivate(w, r, acc.ID, spec)
	default:
		app.MethodNotAllowed(w, r)
	}
}
