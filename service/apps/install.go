package apps

import (
	"encoding/json"
	"fmt"
	"io"
	"mu/internal/app"
	"mu/internal/auth"
	"net/http"
	"strings"
)

// Installation accepts a local document, never a remote URL or account data.
// The existing creation boundary assigns ownership and a fresh private app.
func installHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	_, acc, err := auth.RequireAdmin(r)
	if err != nil {
		app.Forbidden(w, r, "Only the server operator can install apps")
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		app.MethodNotAllowed(w, r)
		return
	}
	auth.SetCSRFCookie(w, r)
	if r.Method == http.MethodPost {
		r.Body = http.MaxBytesReader(w, r.Body, 2*MaxHTMLSize)
		if err := r.ParseMultipartForm(2 * MaxHTMLSize); err != nil {
			app.BadRequest(w, r, "Choose an app package under 512KB")
			return
		}
		if r.MultipartForm != nil {
			defer r.MultipartForm.RemoveAll()
		}
		if !auth.StrictCSRF(r) {
			app.Forbidden(w, r, "Reload and try again")
			return
		}
		if r.PostFormValue("confirm") != "yes" {
			app.BadRequest(w, r, "Confirm that you trust the app source")
			return
		}
		file, _, err := r.FormFile("package")
		if err != nil {
			app.BadRequest(w, r, "Choose a JSON app package")
			return
		}
		defer file.Close()
		spec, err := readInstallation(file)
		if err != nil {
			app.BadRequest(w, r, err.Error())
			return
		}
		installPrivate(w, r, acc.ID, spec)
		return
	}
	body := `<p>Find maintained apps in <a href="https://github.com/micro/xyz">micro/xyz</a>. Its README explains how to export an app as a JSON package. You can also ask another assistant to produce the format below.</p><details><summary>App package format</summary><p>A UTF-8 JSON file with a name and self-contained HTML. Slug, description, tags and SVG icon are optional.</p><pre>{
  "name": "Hello",
  "slug": "hello-app",
  "description": "My first app",
  "tags": "example",
  "html": "&lt;h1&gt;Hello&lt;/h1&gt;"
}</pre><p>See <a href="/developers#build-apps">app creation and assistant connections</a> for SDK and service access.</p></details><p>Install a self-contained app from a JSON package on this server. It starts private and free to open. Existing apps and their data are not replaced.</p><p>Packages contain name, slug, description, tags, icon and HTML. Separate asset files and remote catalogue installation are not supported here yet. Connected services may require configuration and credits.</p><form method="POST" enctype="multipart/form-data" class="form record-editor">` + app.CSRFField(auth.CSRFToken(r)) + `<label class="field-label">App package<input type="file" name="package" accept=".json,application/json" required></label><label class="check-label"><input type="checkbox" name="confirm" value="yes" required> I trust the source of this app and want to install it.</label><div class="form-actions"><button type="submit">Install privately</button></div></form>`
	app.Respond(w, r, app.Response{Title: "Import an app", HTML: app.EditorPage("/apps", "Apps", body)})
}

func installPrivate(w http.ResponseWriter, r *http.Request, owner string, spec CreateRequest) {
	a, err := CreateApp(owner, spec.Name, spec.Slug, spec.Description, spec.Tags, spec.HTML, spec.Icon, 0, false)
	if err != nil {
		app.BadRequest(w, r, err.Error())
		return
	}
	http.Redirect(w, r, "/apps/"+a.Slug, http.StatusSeeOther)
}

func readInstallation(r io.Reader) (CreateRequest, error) {
	var spec CreateRequest
	decoder := json.NewDecoder(io.LimitReader(r, 2*MaxHTMLSize+1))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&spec); err != nil {
		return spec, fmt.Errorf("Invalid app package: expected JSON app metadata and HTML")
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return spec, fmt.Errorf("The package must contain one JSON object")
	}
	if strings.TrimSpace(spec.Name) == "" || strings.TrimSpace(spec.HTML) == "" {
		return spec, fmt.Errorf("The package needs a name and HTML")
	}
	if len(spec.Name) > 60 || len(spec.Description) > 1000 || len(spec.Tags) > 200 || len(spec.Icon) > 16384 || len(spec.HTML) > MaxHTMLSize {
		return spec, fmt.Errorf("App package fields exceed their size limits")
	}
	switch spec.Slug {
	case "new", "generate", "builds":
		return spec, fmt.Errorf("Choose a slug that is not a reserved app route")
	}
	// Package visibility and pricing cannot publish or charge on this instance.
	spec.Public = false
	spec.Private = true
	spec.Price = 0
	return spec, nil
}
