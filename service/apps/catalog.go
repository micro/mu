package apps

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/data"
	"mu/internal/safefetch"
	"mu/internal/settings"
)

const defaultCatalogURL = "https://raw.githubusercontent.com/micro/xyz/main/catalog.json"

type catalogEntry struct {
	Slug         string `json:"slug"`
	Name         string `json:"name"`
	Description  string `json:"description"`
	Tags         string `json:"tags"`
	Icon         string `json:"icon"`
	Package      string `json:"package"`
	SHA256       string `json:"sha256"`
	Version      string `json:"version"`
	Requirements string `json:"requirements"`
}
type catalogSnapshot struct {
	URL     string         `json:"url"`
	Fetched time.Time      `json:"fetched"`
	Entries []catalogEntry `json:"entries"`
}

var catalogCache struct {
	sync.Mutex
	snapshot  catalogSnapshot
	attempted time.Time
}

type catalogFetch func(context.Context, string, int64) ([]byte, error)

func fetchCatalog(ctx context.Context, target string, limit int64) ([]byte, error) {
	if _, err := catalogURL(target); err != nil {
		return nil, err
	}
	result, err := safefetch.Fetch(ctx, target, safefetch.Options{MaxBytes: limit, NoRedirect: true})
	if err != nil {
		return nil, err
	}
	if result.Status != http.StatusOK {
		return nil, fmt.Errorf("catalogue download returned %d", result.Status)
	}
	return []byte(result.Body), nil
}
func catalogURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Fragment != "" || u.RawQuery != "" {
		return nil, fmt.Errorf("catalogue URLs must use HTTPS without credentials")
	}
	return u, nil
}
func parseCatalog(body []byte, source string) ([]catalogEntry, error) {
	base, err := catalogURL(source)
	if err != nil {
		return nil, err
	}
	var entries []catalogEntry
	if len(body) > 1<<20 || json.Unmarshal(body, &entries) != nil || len(entries) > 200 {
		return nil, fmt.Errorf("invalid app catalogue")
	}
	seen := map[string]bool{}
	for i := range entries {
		e := &entries[i]
		digest, err := hex.DecodeString(e.SHA256)
		if !slugRe.MatchString(e.Slug) || seen[e.Slug] || strings.TrimSpace(e.Name) == "" || len(e.Name) > 60 || len(e.Description) > 1000 || len(e.Icon) > 16384 || len(e.Tags) > 200 || len(e.Requirements) > 1000 || len(e.Version) > 100 || err != nil || len(digest) != 32 || e.Package == "" {
			return nil, fmt.Errorf("invalid catalogue entry")
		}
		ref, err := url.Parse(e.Package)
		if err != nil {
			return nil, fmt.Errorf("invalid package URL")
		}
		e.Package = base.ResolveReference(ref).String()
		if _, err := catalogURL(e.Package); err != nil {
			return nil, err
		}
		e.SHA256 = strings.ToLower(e.SHA256)
		seen[e.Slug] = true
	}
	return entries, nil
}
func currentCatalog(ctx context.Context, refresh bool, fetch catalogFetch) (catalogSnapshot, error) {
	source := settings.Get("APPS_CATALOG_URL")
	if source == "" {
		source = defaultCatalogURL
	}
	catalogCache.Lock()
	defer catalogCache.Unlock()
	if catalogCache.snapshot.URL != source {
		catalogCache.snapshot = catalogSnapshot{URL: source}
		catalogCache.attempted = time.Time{}
		var saved catalogSnapshot
		if data.LoadJSON(fmt.Sprintf("app-catalog/%x.json", sha256.Sum256([]byte(source))), &saved) == nil && saved.URL == source {
			encoded, _ := json.Marshal(saved.Entries)
			if entries, err := parseCatalog(encoded, source); err == nil {
				saved.Entries = entries
				catalogCache.snapshot = saved
			}
		}
	}
	cached := catalogCache.snapshot
	if !refresh && !cached.Fetched.IsZero() && time.Since(cached.Fetched) < time.Hour {
		return cached, nil
	}
	if time.Since(catalogCache.attempted) < time.Minute && catalogCache.attempted.After(cached.Fetched) {
		return cached, fmt.Errorf("Catalogue refresh is temporarily unavailable. Try again shortly.")
	}
	catalogCache.attempted = time.Now()
	body, err := fetch(ctx, source, 1<<20)
	if err != nil {
		return cached, err
	}
	entries, err := parseCatalog(body, source)
	if err != nil {
		return cached, err
	}
	snapshot := catalogSnapshot{URL: source, Fetched: time.Now(), Entries: entries}
	catalogCache.snapshot = snapshot
	_ = data.SaveJSON(fmt.Sprintf("app-catalog/%x.json", sha256.Sum256([]byte(source))), snapshot)
	return snapshot, nil
}
func catalogHandler(w http.ResponseWriter, r *http.Request) { serveCatalog(w, r, fetchCatalog) }
func serveCatalog(w http.ResponseWriter, r *http.Request, fetch catalogFetch) {
	w.Header().Set("Cache-Control", "private, no-store")
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		app.MethodNotAllowed(w, r)
		return
	}
	_, viewer := auth.TrySession(r)
	admin := viewer != nil && viewer.Admin
	auth.SetCSRFCookie(w, r)
	refresh := false
	if r.Method == http.MethodPost {
		if !admin {
			app.Forbidden(w, r, "Only an administrator can install apps or refresh the catalogue")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		if r.ParseForm() != nil {
			app.BadRequest(w, r, "Invalid catalogue action")
			return
		}
		if !auth.StrictCSRF(r) {
			app.Forbidden(w, r, "Reload and try again")
			return
		}
		if action := r.PostFormValue("action"); action != "install" && action != "refresh" {
			app.BadRequest(w, r, "Invalid catalogue action")
			return
		}
		refresh = r.PostFormValue("action") == "refresh"
	}
	snapshot, loadErr := currentCatalog(r.Context(), refresh, fetch)
	if r.Method == http.MethodPost && !refresh {
		var selected *catalogEntry
		for i := range snapshot.Entries {
			if snapshot.Entries[i].Slug == r.PostFormValue("slug") {
				selected = &snapshot.Entries[i]
				break
			}
		}
		if selected == nil || selected.SHA256 != r.PostFormValue("sha256") {
			app.Error(w, r, http.StatusConflict, "The catalogue changed. Reload it before installing.")
			return
		}
		body, err := fetch(r.Context(), selected.Package, 2*MaxHTMLSize)
		if err != nil {
			app.Error(w, r, http.StatusBadGateway, "The app could not be downloaded. Try again later.")
			return
		}
		digest := fmt.Sprintf("%x", sha256.Sum256(body))
		if digest != selected.SHA256 {
			app.Error(w, r, http.StatusBadGateway, "The downloaded app did not match the catalogue. Refresh and try again.")
			return
		}
		spec, err := readInstallation(strings.NewReader(string(body)))
		if err != nil || spec.Slug != selected.Slug || spec.Name != selected.Name {
			app.BadRequest(w, r, "The app package does not match its catalogue entry")
			return
		}
		installed, err := CreateApp(viewer.ID, spec.Name, spec.Slug, spec.Description, spec.Tags, spec.HTML, spec.Icon, 0, false)
		if err != nil {
			app.BadRequest(w, r, err.Error())
			return
		}
		http.Redirect(w, r, "/apps/"+installed.Slug, http.StatusSeeOther)
		return
	}
	var b strings.Builder
	b.WriteString(`<p>Browse apps to install on your server. Installed apps start private and appear on Home; you can share them when you choose.</p>`)
	actions := app.ActionLink("/apps", "Apps")
	if admin {
		actions += app.ActionLink("/apps/-/install", "Import package") + `<form method="POST" action="/apps/-/catalog">` + app.CSRFField(auth.CSRFToken(r)) + `<button type="submit" name="action" value="refresh">Refresh</button></form>`
	}
	b.WriteString(app.CollectionControls("", actions, ""))
	if loadErr != nil {
		if snapshot.Fetched.IsZero() {
			b.WriteString(`<p role="status">The catalogue is unavailable. Try again later. Apps already installed still work.</p>`)
		} else {
			b.WriteString(`<p role="status">Showing the saved catalogue. The latest version could not be loaded.</p>`)
		}
	}
	if !admin {
		b.WriteString(`<p>An administrator can install apps for this server.</p>`)
	}
	if len(snapshot.Entries) == 0 && loadErr == nil {
		b.WriteString(`<p>No apps in this catalogue yet.</p>`)
	}
	if len(snapshot.Entries) > 0 {
		b.WriteString(`<div class="card-grid app-directory-grid">`)
		for _, e := range snapshot.Entries {
			fmt.Fprintf(&b, `<article class="record-card app-directory-card"><div class="directory-heading"><img class="directory-icon" width="32" height="32" alt="" src="data:image/svg+xml;base64,%s"><h2 class="m-0">%s</h2></div>%s`, base64.StdEncoding.EncodeToString([]byte(e.Icon)), html.EscapeString(e.Name), appDescription(e.Description))
			if e.Requirements != "" {
				fmt.Fprintf(&b, `<p class="text-muted">%s</p>`, html.EscapeString(e.Requirements))
			}
			if admin {
				fmt.Fprintf(&b, `<form method="POST" action="/apps/-/catalog" class="form-actions">%s<input type="hidden" name="action" value="install"><input type="hidden" name="slug" value="%s"><input type="hidden" name="sha256" value="%s"><button type="submit">Install</button></form>`, app.CSRFField(auth.CSRFToken(r)), html.EscapeString(e.Slug), e.SHA256)
			}
			b.WriteString(`</article>`)
		}
		b.WriteString(`</div>`)
	}
	fmt.Fprintf(&b, `<p class="text-muted"><a href="%s">Catalogue source</a></p>`, html.EscapeString(snapshot.URL))
	app.Respond(w, r, app.Response{Title: "App catalogue", HTML: b.String()})
}
