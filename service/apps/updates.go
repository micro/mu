package apps

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/event"
	"mu/internal/settings"
)

// Installation belongs to the installed copy, never to a downloaded package.
// Fingerprint detects local edits before an automatic update can overwrite them.
type Installation struct {
	Placements     []string `json:"placements,omitempty"`
	Catalog        string   `json:"catalog"`
	Slug           string   `json:"slug"`
	Version        string   `json:"version"`
	SHA256         string   `json:"sha256"`
	Fingerprint    string   `json:"fingerprint"`
	Auto           bool     `json:"auto"`
	Managed        bool     `json:"managed,omitempty"`
	SupersededBy   string   `json:"superseded_by,omitempty"`
	ReplacementSHA string   `json:"replacement_sha,omitempty"`
	Retired        bool     `json:"retired,omitempty"`
}

func appFingerprint(a *App) string {
	b, _ := json.Marshal([]any{a.Name, a.Description, a.Tags, a.HTML, a.Icon, a.Mode, a.Config, a.Blocks, a.Spec})
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

func installedCopy(a *App) App {
	c := *a
	if a.Installation != nil {
		i := *a.Installation
		c.Installation = &i
	}
	return c
}

func recordInstallation(slug, source string, entry catalogEntry) {
	mutex.Lock()
	if a := apps[slug]; a != nil {
		a.Installation = &Installation{Placements: entry.Placements, Catalog: source, Slug: entry.Slug, Version: entry.Version, SHA256: entry.SHA256, Fingerprint: appFingerprint(a)}
	}
	mutex.Unlock()
	save()
}

func downloadUpdate(ctx context.Context, entry catalogEntry, fetch catalogFetch) (CreateRequest, error) {
	body, err := fetch(ctx, entry.Package, 2*MaxHTMLSize)
	if err != nil {
		return CreateRequest{}, err
	}
	if fmt.Sprintf("%x", sha256.Sum256(body)) != entry.SHA256 {
		return CreateRequest{}, fmt.Errorf("downloaded app did not match its catalogue checksum")
	}
	spec, err := readInstallation(strings.NewReader(string(body)))
	if err != nil {
		return spec, err
	}
	if spec.Slug != entry.Slug || spec.Name != entry.Name {
		return spec, fmt.Errorf("package does not match the catalogue")
	}
	if issues := runtimeIssues(spec.HTML); len(issues) > 0 {
		return spec, fmt.Errorf("app cannot run: %s", strings.Join(issues, "; "))
	}
	return spec, nil
}

// applyCatalogUpdate checks identity and the reviewed local revision again after
// the download. Saved app/user data, visibility, pricing and local slug stay put.
func applyCatalogUpdate(slug, owner, expected, source string, entry catalogEntry, spec CreateRequest, automatic bool) error {
	if err := checkAppSafety(spec.Name, spec.Description, spec.Tags, spec.HTML, spec.Icon); err != nil {
		return err
	}
	mutex.Lock()
	a := apps[slug]
	if a == nil || a.AuthorID != owner {
		mutex.Unlock()
		return fmt.Errorf("app not found")
	}
	if appFingerprint(a) != expected {
		mutex.Unlock()
		return fmt.Errorf("app changed; reload before updating")
	}
	old := a.Installation
	if automatic && (old == nil || !old.Auto || old.Catalog != source || old.Slug != entry.Slug || old.Fingerprint != expected || old.Managed && !xyzSyncEnabled()) {
		mutex.Unlock()
		return fmt.Errorf("automatic update is no longer allowed")
	}
	auto := old != nil && old.Auto && old.Catalog == source && old.Slug == entry.Slug
	snapshotVersion(a, "Before catalogue update")
	a.Name, a.Description, a.Tags, a.HTML, a.Icon = spec.Name, spec.Description, spec.Tags, spec.HTML, spec.Icon
	a.Mode = ""
	a.Config = nil
	a.Blocks = nil
	a.Spec = nil
	a.UpdatedAt = time.Now()
	a.Installation = &Installation{Placements: entry.Placements, Catalog: source, Slug: entry.Slug, Version: entry.Version, SHA256: entry.SHA256, Auto: auto, Managed: old != nil && old.Managed, Fingerprint: appFingerprint(a), Retired: old != nil && old.Managed && source == defaultCatalogURL && entry.Retired}
	snapshotVersion(a, "Catalogue "+entry.Version)
	moderation := *a
	mutex.Unlock()
	save()
	if moderation.Public {
		publishModerationReference(moderation)
	}
	event.Publish(event.Event{Type: "apps_updated"})
	return nil
}

func updatesHandler(w http.ResponseWriter, r *http.Request) { serveUpdates(w, r, fetchCatalog) }
func serveUpdates(w http.ResponseWriter, r *http.Request, fetch catalogFetch) {
	w.Header().Set("Cache-Control", "private, no-store")
	_, viewer, err := auth.RequireAdmin(r)
	if err != nil {
		app.Forbidden(w, r, "Only the server operator can manage app updates")
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		app.MethodNotAllowed(w, r)
		return
	}
	auth.SetCSRFCookie(w, r)
	snapshot, loadErr := currentCatalog(r.Context(), false, fetch)
	if r.Method == http.MethodPost {
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		if r.ParseForm() != nil || !auth.StrictCSRF(r) {
			app.Forbidden(w, r, "Reload and try again")
			return
		}
		if r.PostFormValue("action") == "xyz-sync" {
			if !xyzSyncEnabled() || snapshot.URL != defaultCatalogURL {
				app.BadRequest(w, r, "Enable the built-in XYZ catalogue first.")
				return
			}
			go syncUpdates(fetch)
			http.Redirect(w, r, "/apps/-/updates", http.StatusSeeOther)
			return
		}
		if r.PostFormValue("action") == "xyz-updates" {
			if settings.Source(xyzSyncSetting) == "env" {
				app.BadRequest(w, r, "XYZ updates are configured by the server environment")
				return
			}
			value := r.PostFormValue("enabled")
			if value != "on" && value != "off" {
				app.BadRequest(w, r, "Invalid update setting")
				return
			}
			if err := settings.Store(xyzSyncSetting, value); err != nil {
				app.Error(w, r, 500, "Could not save the update setting")
				return
			}
			if value == "on" {
				go runAutomaticUpdates()
			}
			http.Redirect(w, r, "/apps/-/updates", http.StatusSeeOther)
			return
		}
		slug := r.PostFormValue("app")
		mutex.RLock()
		existing := apps[slug]
		var local App
		if existing != nil {
			local = installedCopy(existing)
		}
		mutex.RUnlock()
		if existing == nil || local.AuthorID != viewer.ID || isManagedXYZ(&local) {
			app.Forbidden(w, r, "You can only update your own apps")
			return
		}
		if r.PostFormValue("action") == "auto" {
			mutex.Lock()
			a := apps[slug]
			if a == nil || a.AuthorID != viewer.ID || a.Installation == nil || a.Installation.Catalog != snapshot.URL {
				mutex.Unlock()
				app.BadRequest(w, r, "Link this app to the catalogue first")
				return
			}
			a.Installation.Auto = r.PostFormValue("enabled") == "yes"
			mutex.Unlock()
			save()
			http.Redirect(w, r, "/apps/-/updates", http.StatusSeeOther)
			return
		}
		if r.PostFormValue("action") != "update" {
			app.BadRequest(w, r, "Unknown update action")
			return
		}
		var selected *catalogEntry
		for i := range snapshot.Entries {
			e := &snapshot.Entries[i]
			if e.Slug == r.PostFormValue("source") && e.SHA256 == r.PostFormValue("sha256") {
				selected = e
				break
			}
		}
		if selected == nil {
			app.Error(w, r, http.StatusConflict, "The catalogue changed. Reload before updating.")
			return
		}
		// Linking old installs is explicit and limited to the matching catalogue slug.
		if local.Installation == nil && local.Slug != selected.Slug || local.Installation != nil && (local.Installation.Catalog != snapshot.URL || local.Installation.Slug != selected.Slug) {
			app.BadRequest(w, r, "The app source does not match")
			return
		}
		spec, err := downloadUpdate(r.Context(), *selected, fetch)
		if err == nil {
			err = applyCatalogUpdate(slug, viewer.ID, r.PostFormValue("revision"), snapshot.URL, *selected, spec, false)
		}
		if err != nil {
			app.Error(w, r, http.StatusConflict, err.Error())
			return
		}
		http.Redirect(w, r, "/apps/-/updates", http.StatusSeeOther)
		return
	}
	var b strings.Builder
	b.WriteString(`<section class="record-card"><h2>XYZ catalogue</h2><p>When enabled, Micro installs public apps and updates them in the background. Pausing keeps the versions currently available on this server.</p>`)
	if settings.Source(xyzSyncSetting) == "env" {
		b.WriteString(`<p>Updates are controlled by the server environment.</p>`)
	} else {
		value, label := "on", "Enable automatic updates"
		if xyzSyncEnabled() {
			value, label = "off", "Pause automatic updates"
		}
		fmt.Fprintf(&b, `<form method="post" action="/apps/-/updates" class="form-actions">%s<input type="hidden" name="action" value="xyz-updates"><button name="enabled" value="%s">%s</button></form>`, app.CSRFField(auth.CSRFToken(r)), value, label)
	}
	if snapshot.URL == defaultCatalogURL && xyzSyncEnabled() {
		if !snapshot.Fetched.IsZero() {
			fmt.Fprintf(&b, `<p>Catalogue fetched %s · %d apps</p>`, snapshot.Fetched.UTC().Format("2 Jan 2006 15:04 UTC"), len(snapshot.Entries))
		}
		updatesStatus.RLock()
		message := updatesStatus.message
		updatesStatus.RUnlock()
		fmt.Fprintf(&b, `<form method="post" action="/apps/-/updates" class="form-actions">%s<button name="action" value="xyz-sync">Sync now</button><a href="/apps/-/updates">Refresh status</a></form><p role="status">%s</p>`, app.CSRFField(auth.CSRFToken(r)), html.EscapeString(message))
	}
	b.WriteString(`</section><details class="record-card"><summary>Older app installs</summary>`)
	if loadErr != nil {
		b.WriteString(`<p role="status">The latest catalogue is loading or unavailable. Reload to check again.</p>`)
	}
	b.WriteString(`<p>Each older install keeps its own update preference. Local edits pause its updates. <a href="/apps/-/catalog">Open catalogue</a></p><div class="collection-list">`)
	mutex.RLock()
	var owned []App
	for _, a := range apps {
		if a.AuthorID == viewer.ID && !isManagedXYZ(a) {
			owned = append(owned, installedCopy(a))
		}
	}
	mutex.RUnlock()
	sort.Slice(owned, func(i, j int) bool { return owned[i].Name < owned[j].Name })
	for _, a := range owned {
		sourceSlug := a.Slug
		if a.Installation != nil {
			sourceSlug = a.Installation.Slug
		}
		var entry *catalogEntry
		for i := range snapshot.Entries {
			if snapshot.Entries[i].Slug == sourceSlug {
				entry = &snapshot.Entries[i]
				break
			}
		}
		fmt.Fprintf(&b, `<section class="record-card"><h2>%s</h2>`, html.EscapeString(a.Name))
		if entry == nil || a.Installation != nil && a.Installation.Catalog != snapshot.URL {
			b.WriteString(`<p>No matching source in the configured catalogue. Updates must come from the app’s author.</p></section>`)
			continue
		}
		linked := a.Installation != nil
		edited := linked && a.Installation.Fingerprint != appFingerprint(&a)
		if linked {
			fmt.Fprintf(&b, `<p>Installed: %s · Latest: %s</p>`, html.EscapeString(a.Installation.Version), html.EscapeString(entry.Version))
		}
		if edited {
			b.WriteString(`<p>Locally edited. Automatic updates are paused; updating will replace those edits.</p>`)
		}
		if !linked {
			b.WriteString(`<p>This older app has no tracked source. Replace its code with the matching catalogue app to link future updates. Saved data stays in place.</p>`)
		}
		if !linked || edited || a.Installation.SHA256 != entry.SHA256 {
			label := "Update"
			if !linked {
				label = "Replace code and link updates"
			}
			fmt.Fprintf(&b, `<form method="POST" class="form-actions">%s<input type="hidden" name="action" value="update"><input type="hidden" name="app" value="%s"><input type="hidden" name="source" value="%s"><input type="hidden" name="sha256" value="%s"><input type="hidden" name="revision" value="%s"><button>%s</button></form>`, app.CSRFField(auth.CSRFToken(r)), html.EscapeString(a.Slug), html.EscapeString(entry.Slug), entry.SHA256, appFingerprint(&a), label)
		} else {
			b.WriteString(`<p>Up to date.</p>`)
		}
		if linked {
			enabled, label := "yes", "Enable automatic updates"
			if a.Installation.Auto {
				enabled, label = "no", "Disable automatic updates"
			}
			fmt.Fprintf(&b, `<form method="POST" class="form-actions">%s<input type="hidden" name="action" value="auto"><input type="hidden" name="app" value="%s"><input type="hidden" name="enabled" value="%s"><button>%s</button><a href="/apps/%s/versions">Version history</a></form>`, app.CSRFField(auth.CSRFToken(r)), html.EscapeString(a.Slug), enabled, label, html.EscapeString(a.Slug))
		}
		b.WriteString(`</section>`)
	}
	b.WriteString(`</div></details>`)
	app.Respond(w, r, app.Response{Title: "Apps", HTML: b.String()})
}

var automaticUpdatesOnce sync.Once
var automaticUpdatesMu sync.Mutex

func startAppUpdates() {
	automaticUpdatesOnce.Do(func() {
		go func() {
			runAutomaticUpdates()
			ticker := time.NewTicker(time.Hour)
			defer ticker.Stop()
			for range ticker.C {
				runAutomaticUpdates()
			}
		}()
	})
}

var updatesStatus struct {
	sync.RWMutex
	message string
}

func setUpdateStatus(message string) {
	updatesStatus.Lock()
	updatesStatus.message = message
	updatesStatus.Unlock()
}

func runAutomaticUpdates() { syncUpdates(fetchCatalog) }

func syncUpdates(fetch catalogFetch) {
	if !automaticUpdatesMu.TryLock() {
		return
	}
	defer automaticUpdatesMu.Unlock()
	mutex.RLock()
	enabled := xyzSyncEnabled()
	for _, a := range apps {
		if a.Installation != nil && a.Installation.Auto && !a.Installation.Managed {
			enabled = true
			break
		}
	}
	mutex.RUnlock()
	if !enabled {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	setUpdateStatus("Syncing the catalogue…")
	_, _ = currentCatalog(ctx, true, fetch)
	if awaitCatalog(ctx) != nil {
		setUpdateStatus("Catalogue sync timed out. Try again.")
		return
	}
	snapshot, err := currentCatalog(ctx, false, fetch)
	if err != nil {
		setUpdateStatus("Could not refresh the catalogue. " + err.Error())
		return
	}
	failures := 0
	if xyzSyncEnabled() && snapshot.URL == defaultCatalogURL {
		failures = syncXYZApps(ctx, snapshot, fetch)
	}
	failures += updateInstalledApps(ctx, snapshot, fetch)
	if xyzSyncEnabled() && snapshot.URL == defaultCatalogURL {
		if err := markXYZSupersessions(snapshot); err != nil {
			failures++
			app.Log("apps", "Could not save catalogue retirement and replacements: %v", err)
		}
	}
	switch {
	case ctx.Err() != nil:
		setUpdateStatus("Sync timed out. Some apps may still need updates.")
	case failures > 0:
		setUpdateStatus(fmt.Sprintf("Sync finished with %d package errors. Check the server log for details.", failures))
	default:
		setUpdateStatus("Sync complete.")
	}
}
func updateInstalledApps(ctx context.Context, snapshot catalogSnapshot, fetch catalogFetch) (failures int) {
	mutex.RLock()
	var candidates []App
	for _, a := range apps {
		if a.Installation != nil && a.Installation.Auto && a.Installation.Catalog == snapshot.URL && (!a.Installation.Managed || xyzSyncEnabled()) && a.Installation.Fingerprint == appFingerprint(a) {
			candidates = append(candidates, installedCopy(a))
		}
	}
	mutex.RUnlock()
	for _, a := range candidates {
		if ctx.Err() != nil {
			return
		}
		for _, entry := range snapshot.Entries {
			if entry.Slug != a.Installation.Slug || entry.SHA256 == a.Installation.SHA256 || a.Installation.Managed && !xyzPackage(entry.Package) {
				continue
			}
			spec, err := downloadUpdate(ctx, entry, fetch)
			if err == nil {
				err = applyCatalogUpdate(a.Slug, a.AuthorID, a.Installation.Fingerprint, snapshot.URL, entry, spec, true)
			}
			if err != nil {
				failures++
				app.Log("apps", "Update %s failed: %v", a.Slug, err)
			}
		}
	}
	return
}
