package apps

import (
	"embed"
	"encoding/json"
	"fmt"
	htmlpkg "html"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/data"
	"mu/internal/event"
	"mu/internal/flag"
	"mu/internal/model"
	"mu/internal/quota"
	"mu/internal/service"
	"mu/service/apps/micro"

	"github.com/google/uuid"
)

// MaxHTMLSize is the maximum size of an app's HTML content (256KB).
const MaxHTMLSize = 256 * 1024

// MaxStoreValueSize is the maximum size of a single store value (64KB).
const MaxStoreValueSize = 64 * 1024

// MaxStoreKeys is the maximum number of keys per app+user.
const MaxStoreKeys = 100

// Version represents a snapshot of an app at a point in time.
type Version struct {
	Number int    `json:"number"`
	HTML   string `json:"html"`
	// Spec is snapshotted alongside the HTML so restoring a version restores
	// both together; otherwise a rollback would leave the editable spec
	// describing an app the markup no longer matches.
	Spec    *micro.Spec `json:"spec,omitempty"`
	Name    string      `json:"name"`
	Icon    string      `json:"icon,omitempty"`
	SavedAt time.Time   `json:"saved_at"`
	Summary string      `json:"summary,omitempty"` // optional change description
}

// MaxVersions is the maximum number of versions kept per app.
const MaxVersions = 50

// App represents an app.
// Block is a named, independent unit of app logic.
// Framework apps are assembled from blocks instead of a single HTML blob.
type Block struct {
	ID          string `json:"id"`
	Code        string `json:"code"`        // JS code for this block
	Description string `json:"description"` // What this block does
}

// AppConfig holds framework app configuration.
type AppConfig struct {
	Layout string   `json:"layout,omitempty"` // list, grid, dashboard
	Tabs   []AppTab `json:"tabs,omitempty"`
}

// AppTab defines a tab in a framework app.
type AppTab struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type App struct {
	Installation *Installation `json:"installation,omitempty"`
	Source       string        `json:"source,omitempty"` // Opaque provenance supplied by the authenticated caller.
	ID           string        `json:"id"`
	Slug         string        `json:"slug"`
	PublicSlug   string        `json:"public_slug,omitempty"`
	Name         string        `json:"name"`
	Description  string        `json:"description"`
	AuthorID     string        `json:"author_id"`
	Author       string        `json:"author"`
	Icon         string        `json:"icon"`
	HTML         string        `json:"html"` // Raw mode: complete HTML
	// Spec is the micro-app spec the HTML was rendered from. Kept so the app
	// can be edited structurally instead of by re-deriving intent from markup.
	// Nil for apps built before specs were stored, and for raw HTML apps.
	Spec   *micro.Spec `json:"spec,omitempty"`
	Mode   string      `json:"mode,omitempty"`   // "" or "raw" = HTML blob, "framework" = blocks
	Config *AppConfig  `json:"config,omitempty"` // Framework mode config
	Blocks []Block     `json:"blocks,omitempty"` // Framework mode blocks
	Tags   string      `json:"tags"`
	// Official marks an app that ships with the instance. Set from the seed on
	// older releases and never from a request, because it
	// is the difference between "we wrote this" and "somebody did", and a flag
	// a user can set says nothing.
	Official bool `json:"official,omitempty"`
	// Order is where an official app sits in the directory, low first. Zero for
	// everything else, which is sorted by its own rules underneath.
	Cents      int       `json:"price_usd_cents,omitempty"`
	Order      int       `json:"order,omitempty"`
	Price      int       `json:"price"`    // Credits per hour (0 = free)
	Earnings   int       `json:"earnings"` // Total credits earned by author
	Public     bool      `json:"public"`
	Unlisted   bool      `json:"unlisted,omitempty"`
	Installs   int       `json:"installs"`
	ForkedFrom string    `json:"forked_from,omitempty"`
	Versions   []Version `json:"versions,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// QuotaCheck is set by main.go to check wallet credits before a metered call.
var QuotaCheck func(r *http.Request, op string) (bool, int, error)

// ChargeUse checks the ledger for a valid pass. Only an explicit
// confirmation may create one. The result reports whether it is new.
var ChargeUse func(payer, author, slug, id string, price int, confirm bool) (bool, error)

var (
	mutex sync.RWMutex
	apps  = map[string]*App{} // slug -> App

	slugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,48}[a-z0-9]$`)
)

// RenderHTML returns the full HTML for an app. For raw mode, returns HTML as-is.
// For framework mode, assembles the shell + blocks into a complete page.
func (a *App) RenderHTML() string {
	if a.Mode != "framework" || len(a.Blocks) == 0 {
		return a.HTML
	}

	// Assemble framework app from blocks
	var sb strings.Builder
	sb.WriteString(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="UTF-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<link rel="stylesheet" href="/apps/sdk.css">
</head>
<body>
<div class="mu-app-shell">
  <h2 class="mu-app-header" id="mu-app-header"></h2>
  <div class="mu-app-tabs" id="mu-app-tabs"></div>
  <div class="mu-app-search" id="mu-app-search">
    <input type="text" id="mu-search-input" placeholder="Search...">
  </div>
  <div id="mu-app"></div>
</div>
<script src="/apps/sdk.js"></script>
<script>
`)

	// Write config
	layout := "list"
	if a.Config != nil && a.Config.Layout != "" {
		layout = a.Config.Layout
	}
	sb.WriteString(fmt.Sprintf("app.config({name:%q,layout:%q", a.Name, layout))
	if a.Config != nil && len(a.Config.Tabs) > 0 {
		sb.WriteString(",tabs:[")
		for i, t := range a.Config.Tabs {
			if i > 0 {
				sb.WriteString(",")
			}
			sb.WriteString(fmt.Sprintf("{id:%q,label:%q}", t.ID, t.Label))
		}
		sb.WriteString("]")
	}
	sb.WriteString("});\n\n")

	// Write each block
	for _, block := range a.Blocks {
		sb.WriteString("// Block: " + block.ID)
		if block.Description != "" {
			sb.WriteString(" — " + block.Description)
		}
		sb.WriteString("\n")
		sb.WriteString(block.Code)
		sb.WriteString("\n\n")
	}

	sb.WriteString("</script>\n</body>\n</html>")
	return sb.String()
}

// snapshotVersion saves the current state as a new version. Must be called with mutex held.
func snapshotVersion(a *App, summary string) {
	num := 1
	if len(a.Versions) > 0 {
		num = a.Versions[len(a.Versions)-1].Number + 1
	}
	v := Version{
		Number:  num,
		HTML:    a.HTML,
		Spec:    a.Spec,
		Name:    a.Name,
		Icon:    a.Icon,
		SavedAt: time.Now(),
		Summary: summary,
	}
	a.Versions = append(a.Versions, v)
	// Trim old versions
	if len(a.Versions) > MaxVersions {
		a.Versions = a.Versions[len(a.Versions)-MaxVersions:]
	}
}

// Load initialises the apps package and loads cached data.
func Load() {
	restorePreviewExpiry()
	if err := service.Register(Spec); err != nil {
		app.Log("apps", "service register failed: %v", err)
	}

	// Load persisted apps if the file exists. A missing file is not an error —
	// it just means a fresh install, which falls through to seeding below.
	if b, err := data.LoadFile("apps.json"); err == nil {
		var loaded []*App
		if jerr := json.Unmarshal(b, &loaded); jerr != nil {
			app.Log("apps", "Failed to load apps.json: %v", jerr)
		} else {
			mutex.Lock()
			for _, a := range loaded {
				if originalApp(a) {
					if items, err := loadItems(a); err == nil {
						indexItems(a, items)
					}
				}
				// A record with no slug has no address: every link built from
				// it comes out as /apps/ or /code?app=, which look live and go
				// nowhere, and each one loaded overwrites the last under the
				// empty key. Old records predate the field, so this is repair
				// rather than validation — give it one and it is a normal app
				// again, reachable and fixable.
				if a.Slug == "" {
					a.Slug = repairSlug(a)
					app.Log("apps", "app %q had no address; it is now /apps/%s", a.Name, a.Slug)
				}
				if len(a.Versions) == 0 && a.Slug == "build-"+a.ID {
					snapshotVersion(a, "Initial version")
				}
				if a.AuthorID == auth.OperatorID && a.Author == "Micro XYZ" && isManagedXYZ(a) {
					a.Author = "Micro"
				}
				unlistWalletPublish(a)
				apps[a.Slug] = a
			}
			// Allocate only after every existing slug has been reserved.
			for _, a := range loaded {
				assignPublicSlug(a)
			}
			mutex.Unlock()
			app.Log("apps", "Loaded %d apps", len(loaded))
		}
	}

	// Ensure the built-in apps exist. Runs every startup so newly-added
	// built-ins reach existing instances too; it only fills gaps.

	flag.RegisterDeleter("app", appModeration{})
	data.RegisterDeleter("app", DeleteApp)
	loadBuilds()
	startAppUpdates()
}

// save persists all apps to disk.
func save() {
	mutex.RLock()
	defer mutex.RUnlock()
	_ = saveLocked()
}

func saveLocked() error {
	list := make([]*App, 0, len(apps))
	for _, a := range apps {
		list = append(list, a)
	}

	sort.Slice(list, func(i, j int) bool {
		return list[i].CreatedAt.Before(list[j].CreatedAt)
	})

	return data.SaveJSON("apps.json", list)
}

func appPublicationRevision(a *App) string {
	if a == nil {
		return ""
	}
	return event.PublicationRevision(a.ID, a.Slug, a.AuthorID, a.Name, a.Description, a.Tags, a.RenderHTML(), a.Icon, fmt.Sprint(a.Public), fmt.Sprint(a.Unlisted))
}

func publishModerationReference(a App) {
	event.PublicationChanged("app", a.Slug, a.AuthorID, appPublicationRevision(&a))
}

// ModerationPublication re-fetches the current explicitly public app. Private
// and unlisted source never enters moderation; wallet publications are
// intentionally unlisted and therefore excluded too.
func ModerationPublication(slug string) (event.PublicationContent, bool) {
	mutex.RLock()
	defer mutex.RUnlock()
	return moderationPublicationLocked(slug)
}
func moderationPublicationLocked(slug string) (event.PublicationContent, bool) {
	a := apps[slug]
	if a == nil || !a.Public || a.Unlisted {
		return event.PublicationContent{}, false
	}
	text := "Description:\n" + a.Description + "\n\nTags:\n" + a.Tags + "\n\nSource:\n" + a.RenderHTML()
	return event.PublicationContent{Kind: "app", ID: slug, Owner: a.AuthorID, Revision: appPublicationRevision(a), Title: a.Name, Text: text}, true
}

func ModerationReferences() []event.Record {
	mutex.RLock()
	defer mutex.RUnlock()
	var refs []event.Record
	for _, a := range apps {
		if a != nil && a.Public && !a.Unlisted && a.AuthorID != "" && !curatedPublication(a) {
			refs = append(refs, event.Record{Type: event.ContentPublished, Service: "app", Account: a.AuthorID, Resource: a.Slug, Version: appPublicationRevision(a)})
		}
	}
	return refs
}
func ModerationHide(c event.PublicationContent, reason string) (bool, string, error) {
	mutex.RLock()
	defer mutex.RUnlock()
	current, ok := moderationPublicationLocked(c.ID)
	operator := reason == "OPERATOR_REVIEW"
	if !ok || current.Owner != c.Owner || current.Revision != c.Revision || !operator && flag.IsApprovedRevision("app", c.ID, c.Revision) {
		return false, "", nil
	}
	var transition string
	var err error
	if operator {
		transition, err = flag.AdminFlagRevisionTransition("app", c.ID, c.Revision, "system:moderation")
	} else {
		transition, err = flag.ModbotFlagTransition("app", c.ID, c.Revision, reason)
	}
	return err == nil && flag.IsHidden("app", c.ID), transition, err
}

// ModerationRestore applies an operator approval only while the exact app
// revision is still canonical. The service lock closes the edit race between
// resolving a pending/hidden submission and clearing its visibility flag.
func ModerationRestore(c event.PublicationContent) (bool, string, error) {
	mutex.RLock()
	current, ok := moderationPublicationLocked(c.ID)
	if !ok || current.Owner != c.Owner || current.Revision != c.Revision {
		mutex.RUnlock()
		return false, "", nil
	}
	transition, err := flag.ApproveRevisionTransitionLocked("app", c.ID, c.Revision)
	mutex.RUnlock()
	return err == nil, transition, err
}

// Preview returns HTML for the home dashboard card.
func Preview() string {
	mutex.RLock()
	defer mutex.RUnlock()

	if len(apps) == 0 {
		return `<p>No apps yet.</p>`
	}

	// Show 3 most recent public apps
	var public []*App
	for _, a := range apps {
		if catalogueVisible(a) && !duplicateXYZLocked(a) {
			public = append(public, a)
		}
	}
	if len(public) == 0 {
		return `<p>No apps yet.</p>`
	}
	sort.Slice(public, func(i, j int) bool {
		return public[i].CreatedAt.After(public[j].CreatedAt)
	})

	var sb strings.Builder
	limit := 3
	if len(public) < limit {
		limit = len(public)
	}
	for _, a := range public[:limit] {
		priceTag := `<span class="text-success text-xs">` + a.priceLabel() + `</span>`
		if a.paid() {
			priceTag = `<span class="text-warn text-xs">` + a.priceLabel() + `</span>`
		}
		sb.WriteString(fmt.Sprintf(`<p class="d-flex items-center gap-2"><img src="/apps/%s/icon.svg" width="20" height="20"><a href="/apps/%s">%s</a> — %s %s</p>`,
			htmlpkg.EscapeString(a.Slug),
			htmlpkg.EscapeString(shareSlugLocked(a.Slug)),
			htmlpkg.EscapeString(a.Name),
			htmlpkg.EscapeString(truncate(a.Description, 50)),
			priceTag,
		))
	}
	paidCount := 0
	for _, a := range public {
		if a.paid() {
			paidCount++
		}
	}
	sb.WriteString(fmt.Sprintf(`<p class="card-desc">%d apps available`, len(public)))
	if paidCount > 0 {
		sb.WriteString(fmt.Sprintf(` · %d paid`, paidCount))
	}
	sb.WriteString(`</p>`)
	sb.WriteString(`<p class="text-xs text-muted">Browse apps or open your own collection.</p>`)
	return sb.String()
}

// Handler handles /apps requests.
func Handler(w http.ResponseWriter, r *http.Request) {
	if id, ok := strings.CutPrefix(r.URL.Path, previewPath); ok {
		servePreview(w, r, id)
		return
	}
	// Route sub-paths
	path := strings.TrimPrefix(r.URL.Path, "/apps")
	path = strings.TrimSuffix(path, "/")
	// Every representation of a private app belongs to its owner, including
	// JSON, versions, icons and the raw document used by the sandbox.
	slug := strings.Split(strings.TrimPrefix(path, "/"), "/")[0]
	if (r.Method == http.MethodGet || r.Method == http.MethodHead) && path == "/"+slug && servePublicLink(w, r, slug) {
		return
	}
	if a := GetApp(slug); a != nil && moderationUnavailable(a) {
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		_, viewer := auth.TrySession(r)
		if viewer == nil || (!viewer.Admin && viewer.ID != a.AuthorID) {
			http.NotFound(w, r)
			return
		}
	}
	if a := GetApp(slug); a != nil && !a.Public {
		if a.Unlisted {
			w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		}
		_, acc := auth.TrySession(r)
		// An unlisted share link must still run as an app. The SDK handlers
		// independently enforce sessions, CSRF, scoped permissions and quotas;
		// visibility should hide author controls and directory placement, not
		// disable the app's runtime.
		unlistedRuntime := a.Unlisted && strings.HasPrefix(path, "/"+slug+"/sdk/")
		unlistedRead := a.Unlisted && r.Method == "GET" && (path == "/"+slug || path == "/"+slug+"/icon.svg")
		if (acc == nil || acc.ID != a.AuthorID) && !unlistedRead && !unlistedRuntime {
			http.NotFound(w, r)
			return
		}
	}

	if (path == "/new" || strings.HasSuffix(path, "/fork")) && !app.SendsJSON(r) {
		_, acc := auth.TrySession(r)
		if acc == nil || !acc.Admin {
			app.Forbidden(w, r, "App authoring is managed by the operator. Ask your assistant to build what you need.")
			return
		}
	}

	switch {
	case path == "" || path == "/":
		if r.URL.Query().Get("view") == "mine" {
			MyAppsHandler(w, r)
			return
		}
		handleList(w, r)
	case path == "/"+slug+"/manifest.webmanifest", path == "/"+slug+"/icon-192.png", path == "/"+slug+"/icon-512.png":
		deviceAsset(w, r, slug, strings.TrimPrefix(path, "/"+slug+"/"))
	case isHomeShortcutPath(path, slug):
		handleHomeShortcut(w, r, slug)
	case path == "/-/resolve":
		resolveHandler(w, r)
	case path == "/-/catalog":
		catalogHandler(w, r)
	case path == "/-/updates":
		updatesHandler(w, r)
	case path == "/-/install":
		installHandler(w, r)
	case path == "/new":
		handleNew(w, r)
	case strings.HasPrefix(path, "/builds/"):
		buildPage(w, r)
	case path == "/generate":
		handleMicroGenerate(w, r)
	case path == "/services.js" || path == "/services.d.ts":
		namedSDK(w, r)
	case path == "/sdk.js":
		handleSDK(w, r)
	case path == "/sdk.css":
		handleStaticFile(w, "static/sdk.css", "text/css")
	case path == "/"+slug+"/project.zip":
		projectDownload(w, r, slug)
	case path == "/"+slug+"/diagnostics":
		handleDiagnostic(w, r, slug)
	case path == "/"+slug+"/items":
		itemEditor(w, r, slug)
	case path == "/"+slug+"/sdk/item":
		itemPayment(w, r, slug)
	case path == "/"+slug+"/buy":
		buy(w, r, slug)
	case strings.HasSuffix(path, "/share"):
		handleShare(w, r, slug)
	case strings.HasSuffix(path, "/ai-edit"):
		slug := strings.TrimSuffix(strings.TrimPrefix(path, "/"), "/ai-edit")
		handleAIEdit(w, r, slug)
	case strings.HasSuffix(path, "/edit"):
		slug := strings.TrimSuffix(strings.TrimPrefix(path, "/"), "/edit")
		handleEdit(w, r, slug)
	case strings.HasSuffix(path, "/versions"):
		slug := strings.TrimSuffix(strings.TrimPrefix(path, "/"), "/versions")
		handleVersions(w, r, slug)
	case strings.HasSuffix(path, "/embed"):
		slug := strings.TrimSuffix(strings.TrimPrefix(path, "/"), "/embed")
		handleEmbed(w, r, slug)
	case strings.HasSuffix(path, "/fork"):
		slug := strings.TrimSuffix(strings.TrimPrefix(path, "/"), "/fork")
		handleFork(w, r, slug)
	case strings.HasSuffix(path, "/icon.svg"):
		slug := strings.TrimSuffix(strings.TrimPrefix(path, "/"), "/icon.svg")
		handleIcon(w, r, slug)
	case strings.HasSuffix(path, "/sdk/learn"):
		slug := strings.TrimSuffix(strings.TrimPrefix(path, "/"), "/sdk/learn")
		handleSDKLearn(w, r, slug)
	case strings.HasSuffix(path, "/sdk/ai"):
		slug := strings.TrimSuffix(strings.TrimPrefix(path, "/"), "/sdk/ai")
		handleSDKAI(w, r, slug)
	case strings.HasSuffix(path, "/sdk/store"):
		slug := strings.TrimSuffix(strings.TrimPrefix(path, "/"), "/sdk/store")
		handleSDKStore(w, r, slug)
	case strings.HasSuffix(path, "/sdk/db"):
		slug := strings.TrimSuffix(strings.TrimPrefix(path, "/"), "/sdk/db")
		handleSDKDB(w, r, slug)
	case strings.HasSuffix(path, "/sdk/fetch"):
		slug := strings.TrimSuffix(strings.TrimPrefix(path, "/"), "/sdk/fetch")
		handleSDKFetch(w, r, slug)
	case strings.HasSuffix(path, "/sdk/services"):
		slug := strings.TrimSuffix(strings.TrimPrefix(path, "/"), "/sdk/services")
		handleSDKServices(w, r, slug)
	case strings.HasSuffix(path, "/sdk/service"):
		slug := strings.TrimSuffix(strings.TrimPrefix(path, "/"), "/sdk/service")
		handleSDKService(w, r, slug)
	case strings.HasSuffix(path, "/delete") && r.Method == "POST":
		slug := strings.TrimSuffix(strings.TrimPrefix(path, "/"), "/delete")
		handleDelete(w, r, slug)
	default:
		slug := strings.TrimPrefix(path, "/")
		if r.Method == "DELETE" {
			handleDelete(w, r, slug)
		} else if r.Method == "PATCH" || (r.Method == "POST" && app.SendsJSON(r)) {
			handleUpdate(w, r, slug)
		} else if app.WantsJSON(r) {
			handleView(w, r, slug)
		} else {
			// /apps/slug serves the app directly
			handleApp(w, r, slug)
		}
	}
}

// sortForDirectory orders the apps directory with nobody's apps first, which
// is the ordering for a caller that has no reader — see sortForReader for the
// page, which does.
//
// One comparator because there were two, character for character, in
// handleList and Public — and a list that is ordered twice is a list that will
// eventually be ordered two ways.
func sortForDirectory(list []*App) { sortForReader(list, "") }

// sortForReader orders the directory for the person looking at it: yours
// first, then everybody else's by installs and recency, then the ones that
// ship with the instance.
//
// Official used to lead, on the argument that a first-time reader is asking
// what this thing can do and a calculator somebody uploaded is not the answer.
// That is right for a first-time reader and wrong every time after: the apps
// you wrote were filed under "From the community", below a fixed list you have
// already read, on your own server. The first visit is one visit; the page is
// for the person who lives here.
//
// Empty viewer keeps the old order exactly. The API listing has no reader to
// be relative to, and an ordering that varied by who asked would make a cached
// response wrong for the next caller.
func sortForReader(list []*App, viewerID string) {
	mine := func(a *App) bool { return viewerID != "" && a.AuthorID == viewerID }

	sort.Slice(list, func(i, j int) bool {
		a, b := list[i], list[j]
		if am, bm := mine(a), mine(b); am != bm {
			return am
		}
		if a.Official != b.Official {
			// A stranger gets the catalogue and the person who lives here gets
			// their own things: officials lead when there is no reader to be
			// relative to, and come last when there is. Both readings of "what
			// goes at the top" are correct, for different readers, and the
			// viewer is the only thing that can tell them apart.
			if viewerID == "" {
				return a.Official
			}
			return !a.Official
		}
		if a.Official {
			if a.Order != b.Order {
				return a.Order < b.Order
			}
			return a.Slug < b.Slug
		}
		if a.Installs != b.Installs {
			return a.Installs > b.Installs
		}
		return a.CreatedAt.After(b.CreatedAt)
	})
}

// handleList shows all public apps.
func handleList(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	_, viewer := auth.TrySession(r)
	owner := ""
	if viewer != nil {
		owner = viewer.ID
	}
	author := r.URL.Query().Get("author")
	if r.Method == http.MethodPost {
		r.Body = http.MaxBytesReader(w, r.Body, 16384)
		if err := r.ParseForm(); err != nil {
			app.RespondError(w, 400, "Invalid filters")
			return
		}
		author = r.PostFormValue("author")
	}
	mutex.RLock()
	var list []*App
	for _, a := range apps {
		if duplicateXYZLocked(a) || author != "" && (a.AuthorID != author || !catalogueVisible(a)) {
			continue
		}
		if !a.Official && (catalogueVisible(a) || (owner != "" && a.AuthorID == owner)) {
			list = append(list, a)
		}
	}
	mutex.RUnlock()

	sortForReader(list, owner)

	if app.WantsJSON(r) {
		// Strip HTML from JSON response
		type appSummary struct {
			Visibility  string `json:"visibility"`
			Pricing     string `json:"pricing"`
			Cents       int    `json:"price_usd_cents,omitempty"`
			Slug        string `json:"slug"`
			Name        string `json:"name"`
			Description string `json:"description"`
			Author      string `json:"author"`
			Tags        string `json:"tags"`
			Price       int    `json:"price"`
			Installs    int    `json:"installs"`
			CanEdit     bool   `json:"can_edit"`
			Public      bool   `json:"public"`
		}
		summaries := make([]appSummary, len(list))
		price := listingPrice(owner)
		for i, a := range list {
			summaries[i] = appSummary{Visibility: a.visibilityLabel(), Pricing: price(a),
				Slug:        a.Slug,
				Name:        a.Name,
				Description: a.Description,
				Author:      a.Author,
				Tags:        a.Tags,
				Price:       a.Price, Cents: a.Cents,
				Installs: a.Installs,
				CanEdit:  viewer != nil && (viewer.Admin || a.AuthorID == owner), Public: catalogueVisible(a),
			}
		}
		app.RespondJSON(w, summaries)
		return
	}

	appDirectory(w, r, list, viewer)
}

func handleNew(w http.ResponseWriter, r *http.Request) {
	if r.Method == "POST" {
		handleCreate(w, r)
		return
	}

	_, _, err := auth.RequireSession(r)
	if err != nil {
		app.Unauthorized(w, r)
		return
	}
	var sb strings.Builder

	auth.SetCSRFCookie(w, r)
	sb.WriteString(`<form method="POST" action="/apps/new" class="form record-editor document-editor">` + app.CSRFField(auth.CSRFToken(r)))
	sb.WriteString(`<label class="field-label">Name`)
	sb.WriteString(`<input type="text" name="name" required maxlength="60" class="form-input w-full" placeholder="Pomodoro Timer"></label>`)
	sb.WriteString(`<label class="field-label">Description`)
	sb.WriteString(`<input type="text" name="description" maxlength="200" class="form-input w-full" placeholder="A simple 25-minute focus timer"></label>`)
	sb.WriteString(`<label class="field-label">Tags <span class="text-muted text-xs">(comma-separated, optional)</span>`)
	sb.WriteString(`<input type="text" name="tags" maxlength="200" class="form-input w-full" placeholder="productivity, timer"></label>`)
	sb.WriteString(`<div class="editor-layout"><label class="field-label">HTML (your app — max 256KB)`)
	sb.WriteString(`<textarea id="new-app-code" data-preview-target="new-app-preview" name="html" required class="code-editor" placeholder="<h1>Hello World</h1>"></textarea></label><div><h3 class="m-0 mb-2">Preview</h3><iframe id="new-app-preview" title="App preview" class="preview-frame" sandbox="allow-scripts"></iframe><p class="note">Preview is isolated. Connected services are available when you open the saved app.</p></div></div>`)
	sb.WriteString(`<label class="field-label">Price per hour <span class="text-muted text-xs">(credits, 0 = free)</span>`)
	sb.WriteString(`<input type="number" name="price" min="0" max="1000" value="0" class="form-input w-full" placeholder="0"></label>`)
	sb.WriteString(`<label class="check-label"><input type="checkbox" name="public" value="1" class="w-auto m-0"> Public</label>`)
	sb.WriteString(`<p class="note">Set a price and keep all of it. Free apps cost nothing to use.</p>`)
	sb.WriteString(`<div class="form-actions"><button type="submit" class="btn">Create</button></div>`)
	sb.WriteString(`</form>`)

	app.Respond(w, r, app.Response{
		Title:       "New app",
		Description: "Create an app from your own HTML.",
		HTML:        app.EditorPage("/apps?view=mine", "My apps", sb.String()),
	})
}

// handleCreate processes app creation (POST).
func handleCreate(w http.ResponseWriter, r *http.Request) {
	_, acc, err := auth.RequireSession(r)
	if err != nil {
		app.Unauthorized(w, r)
		return
	}

	var name, slug, icon, description, tags, html string
	var public bool
	var price int

	if app.SendsJSON(r) {
		var req struct {
			Name        string `json:"name"`
			Slug        string `json:"slug"`
			Icon        string `json:"icon"`
			Description string `json:"description"`
			Tags        string `json:"tags"`
			Category    string `json:"category"` // backward compat
			HTML        string `json:"html"`
			Public      *bool  `json:"public"`
			Price       int    `json:"price"`
		}
		if err := app.DecodeJSON(r, &req); err != nil {
			app.RespondError(w, http.StatusBadRequest, "Invalid JSON")
			return
		}
		name = req.Name
		slug = req.Slug
		icon = req.Icon
		description = req.Description
		tags = req.Tags
		if tags == "" {
			tags = req.Category // backward compat
		}
		html = req.HTML
		if req.Public != nil {
			public = *req.Public
		} else {
			public = false
		}
		price = req.Price
	} else {
		r.ParseForm()
		name = strings.TrimSpace(r.FormValue("name"))
		slug = strings.TrimSpace(r.FormValue("slug"))
		description = strings.TrimSpace(r.FormValue("description"))
		tags = strings.TrimSpace(r.FormValue("tags"))
		html = r.FormValue("html")
		public = r.FormValue("public") == "1"
		fmt.Sscanf(r.FormValue("price"), "%d", &price)
		if key := r.PostFormValue("starter_copy"); key != "" {
			if !auth.StrictCSRF(r) {
				app.Forbidden(w, r, "Reload Studio and try again")
				return
			}
			example, source, err := loadStarterCopy(r.Context(), key, fetchCatalog)
			if err != nil {
				app.Error(w, r, http.StatusBadGateway, "Could not load the verified template. Return to Studio to retry or edit the brief.")
				return
			}
			name, slug, description, tags = example.name, key, example.description, example.tags
			html, icon, price, public = source, example.icon, 0, false
		}
	}

	newApp, err := CreateApp(acc.ID, name, slug, description, tags, html, icon, price, public)
	if err != nil {
		app.Error(w, r, http.StatusBadRequest, err.Error())
		return
	}

	// Notify home dashboard to refresh
	event.Publish(event.Event{Type: "apps_updated"})

	if app.WantsJSON(r) || app.SendsJSON(r) {
		app.RespondJSON(w, newApp)
		return
	}
	http.Redirect(w, r, "/apps/"+newApp.Slug, http.StatusSeeOther)
}

// handleView shows a single app page.
func handleView(w http.ResponseWriter, r *http.Request, slug string) {
	mutex.RLock()
	a, ok := apps[slug]
	mutex.RUnlock()
	if !ok {
		app.Error(w, r, http.StatusNotFound, "App not found")
		return
	}
	if moderationUnavailable(a) {
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		_, viewer := auth.TrySession(r)
		if viewer == nil || (!viewer.Admin && viewer.ID != a.AuthorID) {
			http.NotFound(w, r)
			return
		}
	}

	// JSON requests get the full app data
	if app.WantsJSON(r) {
		copy := *a
		if _, viewer := auth.TrySession(r); viewer == nil || viewer.ID != a.AuthorID {
			if a.paid() {
				copy.HTML = ""
				copy.Spec = nil
				copy.Blocks = nil
				copy.Config = nil
			}
			copy.Source = ""
			copy.Installation = nil
			copy.Versions = nil
		}
		app.RespondJSON(w, &copy)
		return
	}

	var sb strings.Builder
	sb.WriteString(`<div class="collection-head"><a href="/apps">All apps</a></div>`)
	sb.WriteString(fmt.Sprintf(`<div class="d-flex gap-3 items-center mb-3"><img src="/apps/%s/icon.svg" width="32" height="32"><div><p class="card-desc m-0">%s</p></div></div>`,
		htmlpkg.EscapeString(a.Slug), htmlpkg.EscapeString(a.Description)))
	tagsInfo := ""
	if a.Tags != "" {
		tagsInfo = " · " + htmlpkg.EscapeString(a.Tags)
	}
	forkedInfo := ""
	if a.ForkedFrom != "" {
		forkedInfo = fmt.Sprintf(` · forked from <a href="/apps/%s">%s</a>`, htmlpkg.EscapeString(a.ForkedFrom), htmlpkg.EscapeString(a.ForkedFrom))
	}
	savedInfo := ""
	if !a.UpdatedAt.Equal(a.CreatedAt) {
		savedInfo = " · updated " + a.UpdatedAt.Format("2 Jan 2006 15:04")
	}
	versionInfo := ""
	if len(a.Versions) > 1 {
		versionInfo = fmt.Sprintf(` · <a href="/apps/%s/versions">v%d</a>`, htmlpkg.EscapeString(a.Slug), a.Versions[len(a.Versions)-1].Number)
	}
	_, detailAcc, detailErr := auth.RequireSession(r)
	included := detailErr == nil && a.bundleAccess(detailAcc.ID)
	priceInfo := ""
	if a.paid() {
		priceInfo = ` · <span class="text-warn semibold">` + a.displayPrice(included) + `</span>`
	} else {
		priceInfo = ` · <span class="text-success">Free</span>`
	}
	sb.WriteString(fmt.Sprintf(`<p class="text-sm text-muted">by %s%s%s · %d launches%s%s%s</p>`,
		htmlpkg.EscapeString(a.Author),
		tagsInfo,
		priceInfo,
		a.Installs,
		savedInfo,
		versionInfo,
		forkedInfo,
	))

	// Action buttons
	launchLabel := "Launch App"
	if a.paid() && !included {
		launchLabel = "Launch App (" + a.priceLabel() + ")"
	}
	// /apps/<slug>, not /apps/<slug>/run. "run" is retired — see embed.go — and
	// nothing routes it: the suffix falls through to the default branch, which
	// takes the whole tail as the slug, fails to find "<slug>/run" in the map,
	// and answers 404. This is the Launch button on an app's own page.
	sb.WriteString(fmt.Sprintf(`<div class="d-flex gap-2 flex-wrap my-3">
<a href="/apps/%s" class="btn">%s</a>`, htmlpkg.EscapeString(a.Slug), launchLabel))
	if detailErr == nil && detailAcc.Admin {
		sb.WriteString(fmt.Sprintf(`<a href="/apps/%s/fork" class="btn btn-plain">Make a copy</a>`,
			htmlpkg.EscapeString(a.Slug)))
	}
	sb.WriteString(`</div>`)

	// Owner/admin controls
	var detailUserID string
	var detailAdmin bool
	if detailErr == nil {
		detailUserID = detailAcc.ID
		detailAdmin = detailAcc.Admin
	}
	if detailAdmin || detailUserID == a.AuthorID {
		sb.WriteString(`<p class="text-sm">`)
		sb.WriteString(fmt.Sprintf(`<a href="/apps/%s/edit" class="text-muted no-underline">Edit</a>`, htmlpkg.EscapeString(a.Slug)))
		sb.WriteString(` · ` + deleteLink(a.Slug, " no-underline"))
		sb.WriteString(`</p>`)
	}

	app.Respond(w, r, app.Response{
		Title:       a.Name,
		Description: a.Description,
		HTML:        sb.String(),
	})
}

// handleEdit shows the editor pre-populated with the app's data for editing.
func handleEdit(w http.ResponseWriter, r *http.Request, slug string) {
	_, acc, err := auth.RequireSession(r)
	if err != nil {
		app.Unauthorized(w, r)
		return
	}

	mutex.RLock()
	a, ok := apps[slug]
	mutex.RUnlock()
	if !ok {
		app.Error(w, r, http.StatusNotFound, "App not found")
		return
	}
	if a.AuthorID != acc.ID && !acc.Admin {
		app.Forbidden(w, r, "You can only edit your own apps")
		return
	}
	if r.URL.Query().Has("progress") {
		w.Header().Set("Cache-Control", "private, no-store")
		status, _ := activeEdits.Load(editKey{acc.ID, slug})
		app.RespondJSON(w, map[string]any{"status": status})
		return
	}
	auth.SetCSRFCookie(w, r)
	var sb strings.Builder
	sb.WriteString(editPageHTML(a))

	app.Respond(w, r, app.Response{
		Title:       "Edit " + a.Name,
		Description: "Edit " + a.Name,
		HTML:        sb.String(),
	})
}

// handleVersions shows version history for an app.
func handleVersions(w http.ResponseWriter, r *http.Request, slug string) {
	mutex.RLock()
	a, ok := apps[slug]
	if ok {
		copy := *a
		a = &copy
	}
	mutex.RUnlock()
	if !ok {
		app.Error(w, r, http.StatusNotFound, "App not found")
		return
	}

	// POST to restore a version (author only)
	if r.Method == "POST" {
		_, acc, err := auth.RequireSession(r)
		if err != nil {
			app.Unauthorized(w, r)
			return
		}
		if a.AuthorID != acc.ID {
			app.Forbidden(w, r, "You can only restore your own apps")
			return
		}
		r.ParseForm()
		numStr := r.FormValue("version")
		num := 0
		fmt.Sscanf(numStr, "%d", &num)
		if num == 0 {
			app.Error(w, r, http.StatusBadRequest, "Invalid version number")
			return
		}
		if _, err := restoreVersion(acc.ID, slug, num, 0); err != nil {
			app.Error(w, r, http.StatusBadRequest, "Could not restore this version")
			return
		}
		http.Redirect(w, r, "/apps/"+slug, http.StatusSeeOther)
		return
	}

	if app.WantsJSON(r) {
		app.RespondJSON(w, summaries(a.Versions))
		return
	}

	_, acc, _ := auth.RequireSession(r)
	isAuthor := acc != nil && acc.ID == a.AuthorID
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf(`<p><a href="/apps/%s">%s</a></p>`, htmlpkg.EscapeString(a.Slug), htmlpkg.EscapeString(a.Name)))
	sb.WriteString(`<h2 class="mb-4">Version History</h2>`)
	if isAuthor && a.Installation == nil && a.Spec == nil && !a.Official {
		sb.WriteString(`<p><a href="/apps/` + htmlpkg.EscapeString(slug) + `/project.zip">Download project</a> · Source files and Git deployment instructions</p>`)
	}

	if len(a.Versions) == 0 {
		sb.WriteString(`<p class="text-muted">No version history yet.</p>`)
	} else {
		// Show newest first
		for i := len(a.Versions) - 1; i >= 0; i-- {
			v := a.Versions[i]
			summary := v.Summary
			if summary == "" {
				summary = "Saved"
			}
			isCurrent := i == len(a.Versions)-1
			currentBadge := ""
			if isCurrent {
				currentBadge = ` <span class="badge-dark">current</span>`
			}
			restoreBtn := ""
			if isAuthor && !isCurrent {
				restoreBtn = fmt.Sprintf(` · <form method="POST" action="/apps/%s/versions" class="form-action d-inline"><input type="hidden" name="version" value="%d"><button type="submit" class="link-button text-sm" onclick="return confirm('Restore version %d?')">Restore</button></form>`,
					htmlpkg.EscapeString(a.Slug), v.Number, v.Number)
			}
			// An id per version, so a link to a particular one lands on it. The
			// transcript on /code links every turn here, and without these every
			// link went to the same place — the top of the list.
			sb.WriteString(fmt.Sprintf(`<div class="tile mb-2" id="v%d">
<div class="d-flex between items-center">
<div><strong>v%d</strong>%s — %s</div>
<span class="text-sm text-muted">%s%s</span>
</div>
</div>`,
				v.Number,
				v.Number,
				currentBadge,
				htmlpkg.EscapeString(summary),
				v.SavedAt.Format("2 Jan 2006 15:04"),
				restoreBtn,
			))
		}
	}

	app.Respond(w, r, app.Response{
		Title:       "Versions — " + a.Name,
		Description: "Version history for " + a.Name,
		HTML:        sb.String(),
	})
}

// handleFork creates a copy of an app under the current user's account.
func handleFork(w http.ResponseWriter, r *http.Request, slug string) {
	_, acc, err := auth.RequireSession(r)
	if err != nil {
		app.Unauthorized(w, r)
		return
	}

	mutex.RLock()
	a, ok := apps[slug]
	mutex.RUnlock()
	if !ok || (a.paid() && acc.ID != a.AuthorID) {
		app.Error(w, r, http.StatusNotFound, "App not found")
		return
	}

	// Generate a unique slug for the fork
	newSlug := slug
	mutex.RLock()
	if err := checkAppSafety(a.Name, a.Description, a.Tags, a.HTML, a.Icon); err != nil {
		mutex.RUnlock()
		app.Error(w, r, http.StatusBadRequest, err.Error())
		return
	}
	base := newSlug
	for i := 2; slugTaken(newSlug); i++ {
		newSlug = fmt.Sprintf("%s-%d", base, i)
	}
	mutex.RUnlock()

	now := time.Now()
	forked := &App{
		ID:          uuid.New().String(),
		Slug:        newSlug,
		Name:        a.Name,
		Description: a.Description,
		AuthorID:    acc.ID,
		Author:      acc.Name,
		Icon:        a.Icon,
		HTML:        a.HTML,
		Tags:        a.Tags,
		Public:      false,
		ForkedFrom:  slug,
		Installs:    0,
		CreatedAt:   now,
		UpdatedAt:   now,
	}

	mutex.Lock()
	snapshotVersion(forked, "Forked from "+a.Name)
	apps[newSlug] = forked
	mutex.Unlock()

	save()

	app.Log("apps", "Forked app %q -> %q by %s", slug, newSlug, acc.ID)
	event.Publish(event.Event{Type: "apps_updated"})

	http.Redirect(w, r, "/apps/"+newSlug+"/edit", http.StatusSeeOther)
}

// ForkApp creates a copy of an app under a new owner. Used by the apps_fork MCP tool.
func ForkApp(slug, newSlug, authorID, authorName string) (*App, error) {
	mutex.RLock()
	a, ok := apps[slug]
	mutex.RUnlock()
	if !ok || ((!catalogueVisible(a) || a.paid()) && a.AuthorID != authorID) {
		return nil, fmt.Errorf("app not found: %s", slug)
	}

	if newSlug == "" {
		newSlug = slug
	}
	newSlug = slugify(newSlug)
	if len(newSlug) < 3 {
		newSlug = "app-" + newSlug
	}

	mutex.Lock()
	if err := checkAppSafety(a.Name, a.Description, a.Tags, a.HTML, a.Icon); err != nil {
		mutex.Unlock()
		return nil, err
	}
	base := newSlug
	for i := 2; slugTaken(newSlug); i++ {
		newSlug = fmt.Sprintf("%s-%d", base, i)
	}

	now := time.Now()
	forked := &App{
		ID:          uuid.New().String(),
		Slug:        newSlug,
		Name:        a.Name,
		Description: a.Description,
		AuthorID:    authorID,
		Author:      authorName,
		Icon:        a.Icon,
		HTML:        a.HTML,
		Tags:        a.Tags,
		Public:      a.Public,
		ForkedFrom:  slug,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	snapshotVersion(forked, "Forked from "+a.Name)
	apps[newSlug] = forked
	mutex.Unlock()
	save()

	app.Log("apps", "Forked app %q -> %q by %s", slug, newSlug, authorID)
	event.Publish(event.Event{Type: "apps_updated"})
	return forked, nil
}

// handleApp renders the app in a sandboxed iframe.
//
// It was handleRun, from when "run" was this service's word for two different
// things: showing an app, and parking a snippet of JavaScript at a temporary
// URL. The second is gone — see embed.go — and this one is not running
// anything either. These are static pages; the browser runs them.
func handleApp(w http.ResponseWriter, r *http.Request, slug string) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Frame-Options", "SAMEORIGIN")
	mutex.RLock()
	a, ok := apps[slug]
	mutex.RUnlock()
	// Installed manifests bind their start URL to the app record ID. If a
	// formerly public app becomes unlisted, preserve that exact installation
	// while continuing to reject stale or recycled slugs. Unlisting removes
	// discovery; it must not remotely break an installation already accepted
	// by the reader.
	if r.URL.Query().Has("launch") && (a == nil || r.URL.Query().Get("launch") != a.ID || (!deviceEligible(a) && !a.Unlisted)) {
		http.NotFound(w, r)
		return
	}
	if !ok {
		app.Error(w, r, http.StatusNotFound, "App not found")
		return
	}
	if moderationUnavailable(a) {
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		_, viewer := auth.TrySession(r)
		if viewer == nil || (!viewer.Admin && viewer.ID != a.AuthorID) {
			http.NotFound(w, r)
			return
		}
	}

	if isStudioRequestsApp(a) && r.URL.Query().Get("raw") != "1" && r.URL.Query().Get("widget") != "1" {
		http.Redirect(w, r, "/studio?view=requests", http.StatusFound)
		return
	}

	if !a.Public && !a.Unlisted {
		_, acc := auth.TrySession(r)
		if acc == nil || acc.ID != a.AuthorID {
			http.NotFound(w, r)
			return
		}
	}

	if a.paid() && paywall(w, r, a) {
		return
	}
	if r.URL.Query().Get("widget") == "1" {
		_, acc := auth.TrySession(r)
		if acc == nil || (!a.Public && acc.ID != a.AuthorID) {
			http.NotFound(w, r)
			return
		}
		if a.paid() && !a.bundleAccess(acc.ID) {
			app.Error(w, r, http.StatusPaymentRequired, "Open this app to review its price.")
			return
		}
	}

	// Count launch (non-raw only, skip author's own launches)
	if r.URL.Query().Get("raw") != "1" && r.URL.Query().Get("widget") != "1" {
		_, acc, _ := auth.RequireSession(r)
		if acc == nil || acc.ID != a.AuthorID {
			mutex.Lock()
			a.Installs++
			mutex.Unlock()
			save()
		}
	}

	// Serve app as full page — no iframe, no sandbox
	// The SDK is injected and uses direct fetch() (same origin, authenticated)
	// The old same-origin SDK stood here: 100 lines of window.mu built on
	// fetch() with the viewer's cookies, including raw get/post helpers
	// documented as taking "any Mu endpoint". It is appShimJS + appBridgeJS in
	// sandbox.go now, split across the boundary it should always have had.

	// The app's own document, in an opaque origin.
	//
	// raw=1 is what the iframe loads, and what the editor preview has always
	// used. It carries the sandbox CSP so that opening this URL directly is no
	// weaker than opening it in the frame — an app is untrusted code either
	// way. window.mu here is the shim that asks the parent; it cannot fetch.
	if r.URL.Query().Get("raw") == "1" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", sandboxCSP)
		// Framed from anywhere, which is what makes an app embeddable — see
		// embed.go. X-Frame-Options: SAMEORIGIN stood here and is what a page
		// with a session needs; this one has neither. sandboxCSP puts the
		// document in an opaque origin with connect-src 'none', so a site that
		// frames it gets a page that cannot read a cookie, cannot reach this
		// instance, and cannot talk to the page around it. That is no more than
		// it would get by copying the HTML.
		rawHTML := a.RenderHTML()
		rawHTML = strings.ReplaceAll(rawHTML, `<script src="/apps/sdk.js"></script>`, "")
		rawHTML = strings.ReplaceAll(rawHTML, `<script src='/apps/sdk.js'></script>`, "")
		// The saved values first, then the shim that reads them. Order matters:
		// localStorage answers synchronously, so what it answers with has to be
		// in the document before anything can ask. injectSDK puts each block
		// straight after <head>, so the last one injected ends up first.
		sdk := appShimJS
		if _, acc := auth.TrySession(r); acc == nil {
			sdk += guestStoreJS
		} else {
			sdk = appSeedJS(a.Slug, acc.ID) + sdk
		}
		rawHTML = injectSDK(rawHTML, sdk+namedShim()+learningShim()+themeShim(a))
		rawHTML = injectSDK(rawHTML, `<meta name="viewport" content="width=device-width, initial-scale=1">`)
		w.Write([]byte(rawHTML))
		return
	}

	// The frame around it, on this origin, holding the bridge. This page is
	// ours; the app cannot reach into it.
	w.Header().Set("Content-Security-Policy", wikipediaParentCSP(w.Header().Get("Content-Security-Policy")))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	owner := ""
	if _, viewer := auth.TrySession(r); viewer != nil {
		owner = viewer.ID
	}
	widget := r.URL.Query().Get("widget") == "1"
	control, head := "", ""
	if widget {
		head = `<meta name="mu-widget-size" content="` + widgetSize(a.RenderHTML()) + `">`
	}
	if !widget {
		edit, actions := "", deviceControls(a)
		if deviceEligible(a) {
			head = deviceHead(a)
		} else if owner != "" && owner == a.AuthorID {
			actions = `<a href="/apps/` + htmlpkg.EscapeString(slug) + `/share">Share</a>`
		} else if a.Public || a.Unlisted {
			head = `<link rel="canonical" href="/apps/` + htmlpkg.EscapeString(shareSlug(slug)) + `">`
			actions = `<button type="button" id="device-share">Share</button>`
		}
		// Owners can edit their own apps directly, including paid apps. Managed
		// XYZ installations are maintained in the catalogue, not here.
		if owner != "" && owner == a.AuthorID && !isManagedXYZ(a) {
			edit = `<a href="/apps/` + htmlpkg.EscapeString(slug) + `/edit">Edit</a>`
		}
		control = appNavigation(r, slug, owner, a.Name, edit, actions)
	}
	if owner != "" {
		auth.SetCSRFCookie(w, r)
	}
	if owner != "" && owner == a.AuthorID {
		mutex.RLock()
		version := latestVersion(a)
		mutex.RUnlock()
		head += `<meta name="mu-diagnostic-version" content="` + fmt.Sprint(version) + `">`
	}
	w.Write([]byte(sandboxPage(a.Slug, a.Name, owner, control, head)))
}

// injectSDK injects a script/HTML block after <head> or at the top of the document.
func injectSDK(html, sdk string) string {
	if idx := strings.Index(strings.ToLower(html), "<head>"); idx >= 0 {
		return html[:idx+6] + sdk + html[idx+6:]
	}
	if idx := strings.Index(strings.ToLower(html), "<body"); idx >= 0 {
		end := strings.Index(html[idx:], ">")
		if end >= 0 {
			pos := idx + end + 1
			return html[:pos] + sdk + html[pos:]
		}
	}
	return sdk + html
}

// handleUpdate processes PATCH requests to update an app.
func handleUpdate(w http.ResponseWriter, r *http.Request, slug string) {
	_, acc, err := auth.RequireSession(r)
	if err != nil {
		app.Unauthorized(w, r)
		return
	}

	mutex.RLock()
	a, ok := apps[slug]
	mutex.RUnlock()
	if !ok {
		app.Error(w, r, http.StatusNotFound, "App not found")
		return
	}
	if a.AuthorID != acc.ID && !acc.Admin {
		app.Forbidden(w, r, "You can only edit your own apps")
		return
	}

	var req struct {
		Name        *string `json:"name"`
		Slug        *string `json:"slug"`
		Icon        *string `json:"icon"`
		Description *string `json:"description"`
		Tags        *string `json:"tags"`
		HTML        *string `json:"html"`
		Public      *bool   `json:"public"`
		Price       *int    `json:"price"`
	}
	if err := app.DecodeJSON(r, &req); err != nil {
		app.RespondError(w, http.StatusBadRequest, "Invalid JSON")
		return
	}

	var safetyFields []string
	for _, field := range []*string{req.Name, req.Description, req.Tags, req.HTML, req.Icon} {
		if field != nil {
			safetyFields = append(safetyFields, *field)
		}
	}
	if err := checkAppSafety(safetyFields...); err != nil {
		app.RespondError(w, http.StatusBadRequest, err.Error())
		return
	}

	// Handle slug change (rename)
	if req.Slug != nil && *req.Slug != "" && *req.Slug != slug {
		newSlug := slugify(*req.Slug)
		if !slugRe.MatchString(newSlug) {
			app.RespondError(w, http.StatusBadRequest, "Invalid slug: 3-50 chars, lowercase letters, numbers, hyphens")
			return
		}
		mutex.Lock()
		if slugTaken(newSlug) {
			mutex.Unlock()
			app.RespondError(w, http.StatusConflict, "Slug already taken")
			return
		}
		previous := *a
		delete(apps, slug)
		a.Slug = newSlug
		a.PublicSlug = ""
		apps[newSlug] = a
		a.UpdatedAt = time.Now()
		current := *a
		mutex.Unlock()
		save()
		if previous.Public {
			publishModerationReference(previous)
			publishModerationReference(current)
		}
		app.RespondJSON(w, map[string]string{"slug": newSlug, "status": "renamed"})
		return
	}

	mutex.Lock()
	wasPublic := a.Public
	if req.Public != nil && *req.Public {
		value := func(next *string, current string) string {
			if next != nil {
				return *next
			}
			return current
		}
		if err := checkAppSafety(value(req.Name, a.Name), value(req.Description, a.Description), value(req.Tags, a.Tags), value(req.HTML, a.HTML), value(req.Icon, a.Icon)); err != nil {
			mutex.Unlock()
			app.RespondError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	// Snapshot current state before applying changes
	changed := false
	if req.HTML != nil && *req.HTML != a.HTML {
		changed = true
	}
	if req.Name != nil && *req.Name != "" && *req.Name != a.Name {
		changed = true
	}

	if req.Name != nil && *req.Name != "" {
		a.Name = *req.Name
	}
	if req.Icon != nil {
		a.Icon = *req.Icon
	}
	if req.Description != nil {
		a.Description = *req.Description
	}
	if req.Tags != nil {
		a.Tags = *req.Tags
	}
	if req.HTML != nil {
		if len(*req.HTML) > MaxHTMLSize {
			mutex.Unlock()
			app.RespondError(w, http.StatusBadRequest, "HTML content exceeds 256KB limit")
			return
		}
		a.HTML = *req.HTML
	}
	if req.Public != nil {
		a.Unlisted = false
		a.Public = *req.Public
		assignPublicSlug(a)
	}
	if req.Price != nil && a.Cents == 0 {
		p := *req.Price
		if p < 0 {
			p = 0
		}
		if p > 1000 {
			p = 1000
		}
		a.Price = p
		if p > 0 {
			a.Unlisted = false
		}
	}
	if changed {
		snapshotVersion(a, "")
	}
	a.UpdatedAt = time.Now()
	moderation := *a
	mutex.Unlock()

	save()
	if wasPublic || moderation.Public {
		publishModerationReference(moderation)
	}

	app.RespondJSON(w, a)
}

// deleteLink is the Delete control, and it posts.
//
// It was written twice and one of the two was a plain <a href>to
// /apps/<slug>/delete with a confirm on it. That route is POST-only, so a
// click was a GET, matched nothing, and 404d — after the confirmation dialog
// had already asked whether you were sure, which is the worst place to find
// out. The other copy did it correctly by fetch, so the same button worked on
// one page and not the other.
//
// Deleting is a write and a write is a POST. Not because the route happens to
// insist: a link is something a browser may follow on its own — prefetched,
// crawled, or opened by anything walking the page — and "delete this app"
// behind a GET is a thing that can happen without a person deciding it.
//
// One function, because three copies of a delete is how one of them ends up
// being the wrong verb. The third is in the editor, which has its own script
// and its own error line, and stays there.
func deleteLink(slug, extraClass string) string {
	esc := htmlpkg.EscapeString(slug)
	return fmt.Sprintf(`<a href="#" class="text-error%s" `+
		`onclick="if(confirm('Delete this app?')){`+
		`fetch('/apps/%s/delete',{method:'POST',credentials:'same-origin'})`+
		`.then(function(r){if(r.ok){window.location='/apps'}else{alert('Could not delete this app.')}})}`+
		`return false;">Delete</a>`, extraClass, esc)
}

// handleDelete deletes an app.
// DeleteApp removes an app by slug (used by admin delete)
func DeleteApp(slug string) error {
	return deleteExactApp(slug, "", saveLocked)
}

func handleDelete(w http.ResponseWriter, r *http.Request, slug string) {
	_, acc, err := auth.RequireSession(r)
	if err != nil {
		app.Unauthorized(w, r)
		return
	}

	mutex.RLock()
	a, ok := apps[slug]
	mutex.RUnlock()
	if !ok {
		app.Error(w, r, http.StatusNotFound, "App not found")
		return
	}
	if a.AuthorID != acc.ID && !acc.Admin {
		app.Forbidden(w, r, "You can only delete your own apps")
		return
	}

	if err := deleteExactApp(slug, a.ID, saveLocked); err != nil {
		app.Error(w, r, http.StatusInternalServerError, "Could not delete this app")
		return
	}

	app.Log("apps", "Deleted app %q by %s", a.Name, acc.ID)

	if app.WantsJSON(r) || app.SendsJSON(r) {
		app.RespondJSON(w, map[string]string{"status": "deleted"})
		return
	}
	http.Redirect(w, r, "/apps", http.StatusSeeOther)
}

// defaultAppIcon is a generic app icon used when no custom icon is set.
const defaultAppIcon = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32" width="32" height="32">
  <rect x="4" y="4" width="24" height="24" rx="4" fill="none" stroke="#555" stroke-width="2"/>
  <circle cx="16" cy="16" r="4" fill="none" stroke="#555" stroke-width="2"/>
</svg>`

// handleIcon serves the SVG icon for an app.
func handleIcon(w http.ResponseWriter, r *http.Request, slug string) {
	mutex.RLock()
	a, ok := apps[slug]
	mutex.RUnlock()
	if !ok {
		app.Error(w, r, http.StatusNotFound, "App not found")
		return
	}

	// An SVG is a document, not a picture.
	//
	// This served model- and user-authored markup as image/svg+xml on this
	// origin with no CSP, no sandbox and no nosniff. Loaded in an <img> that is
	// inert; navigated to directly it is not — an SVG opened as a top-level
	// document runs its own <script>, in micro.mu's origin, with the viewer's
	// session. HttpOnly does not help: the script does not need to read the
	// cookie, it can just make same-origin requests that carry it.
	//
	// Nothing stopped it. ScanApp reads an app's HTML and refuses
	// document.cookie; the icon is a different field and never went through it.
	// internal/imageproxy already refuses image/svg+xml for exactly this reason
	// and that knowledge had not reached here.
	//
	// Two locks, because either alone is a single point of failure for a
	// stored cross-site script. The header is the one that actually holds:
	// sandbox with no allow-scripts means no scripting at all, in an opaque
	// origin, and default-src 'none' means nothing loads. safeIcon is the
	// second, so a copy of these bytes served by some future path that forgets
	// the header is still not a program.
	icon := safeIcon(cleanIcon(a.Icon))
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Content-Security-Policy",
		"sandbox; default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.Write([]byte(icon))
}

// safeIcon takes the executable parts out of an SVG.
//
// Not a general sanitiser and not trying to be — the header above is what makes
// the document inert, and this is the second lock. It removes the three ways
// markup runs: a <script> element, an on* handler attribute, and a javascript:
// URL. <foreignObject> goes too, because it is how arbitrary HTML gets into an
// SVG.
//
// Anything it cannot parse confidently becomes the default icon rather than
// being served with a guess. An app whose icon does not draw is a cosmetic
// fault; one that runs is not.
func safeIcon(icon string) string {
	lower := strings.ToLower(icon)
	for _, bad := range []string{"<script", "</script", "<foreignobject", "javascript:", "<use", "<iframe", "<embed", "<object", "<animate", "<set "} {
		if strings.Contains(lower, bad) {
			return defaultAppIcon
		}
	}
	// on*= — an event handler on any element. Matched on the attribute shape
	// rather than on a list of names, because the list is long and grows.
	if svgHandlerRe.MatchString(icon) {
		return defaultAppIcon
	}
	return icon
}

// svgHandlerRe matches an inline event handler attribute: whitespace, "on",
// letters, then "=". Deliberately loose — this decides whether to fall back to
// the default icon, so a false positive costs a picture and a false negative
// costs the origin.
var svgHandlerRe = regexp.MustCompile(`(?i)[\s"'/]on[a-z]+\s*=`)

// handleSDK serves the SDK JavaScript file.
// cleanIcon fixes common AI-generated SVG issues and falls back to default.
func cleanIcon(icon string) string {
	icon = strings.TrimSpace(icon)

	// Strip markdown fences
	if strings.HasPrefix(icon, "```") {
		icon = strings.TrimPrefix(icon, "```svg\n")
		icon = strings.TrimPrefix(icon, "```xml\n")
		icon = strings.TrimPrefix(icon, "```\n")
		icon = strings.TrimSuffix(icon, "\n```")
		icon = strings.TrimSuffix(icon, "```")
		icon = strings.TrimSpace(icon)
	}

	// Must start with <svg (case insensitive)
	if !strings.HasPrefix(strings.ToLower(icon), "<svg") {
		return defaultAppIcon
	}

	// Add xmlns if missing — browsers won't render SVG without it
	if !strings.Contains(icon, "xmlns") {
		icon = strings.Replace(icon, "<svg", `<svg xmlns="http://www.w3.org/2000/svg"`, 1)
	}

	// Add viewBox if missing
	if !strings.Contains(icon, "viewBox") {
		icon = strings.Replace(icon, "<svg", `<svg viewBox="0 0 32 32"`, 1)
	}

	// Add width/height if missing
	if !strings.Contains(icon, "width=") {
		icon = strings.Replace(icon, "<svg", `<svg width="32" height="32"`, 1)
	}

	return icon
}

func handleSDK(w http.ResponseWriter, r *http.Request) {
	handleStaticFile(w, "static/sdk.js", "application/javascript")
	w.Write([]byte("\n" + learningJS + "\n" + themeScript()))
}

//go:embed static/sdk.css static/sdk.js
var sdkFiles embed.FS

func handleStaticFile(w http.ResponseWriter, path, contentType string) {
	data, err := sdkFiles.ReadFile(path)
	if err != nil {
		http.Error(w, "Not found", 404)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.Write(data)
}

// handleSDKAI proxies AI requests from apps.
func handleSDKAI(w http.ResponseWriter, r *http.Request, slug string) {
	if r.Method != "POST" {
		app.MethodNotAllowed(w, r)
		return
	}
	_, acc, err := auth.RequireSession(r)
	if err != nil {
		app.RespondError(w, http.StatusUnauthorized, "Authentication required")
		return
	}

	var req struct {
		Prompt  string `json:"prompt"`
		Options struct {
			Context string `json:"context"`
		} `json:"options"`
	}
	if err := app.DecodeJSON(r, &req); err != nil {
		app.RespondError(w, http.StatusBadRequest, "Invalid JSON")
		return
	}
	if strings.TrimSpace(req.Prompt) == "" {
		app.RespondError(w, http.StatusBadRequest, "Prompt is required")
		return
	}

	system := "You are an AI agent embedded in an app called '" + slug + "'. Be concise and helpful."
	if req.Options.Context != "" {
		system += "\n\nApp context: " + req.Options.Context
	}

	started := false
	var result string
	err = quota.Run(acc.ID, quota.OpAgentRun, func() error {
		started = true
		result, err = model.Ask(&model.Prompt{
			System:   system,
			Question: req.Prompt,
			Model:    model.BackgroundModel(),
			Priority: model.PriorityHigh,
			Caller:   "app-sdk-ai-" + slug,
		})
		return err
	})
	if err != nil {
		status := http.StatusInternalServerError
		if !started {
			status = http.StatusPaymentRequired
		}
		app.RespondError(w, status, err.Error())
		return
	}

	app.RespondJSON(w, map[string]string{"result": result})
}

// handleSDKStore handles key-value storage for apps.
func handleSDKStore(w http.ResponseWriter, r *http.Request, slug string) {
	if r.Method != "POST" {
		app.MethodNotAllowed(w, r)
		return
	}
	if !slugRe.MatchString(slug) {
		app.RespondError(w, http.StatusBadRequest, "Invalid app")
		return
	}
	_, acc, err := auth.RequireSession(r)
	if err != nil {
		app.RespondError(w, http.StatusUnauthorized, "Authentication required")
		return
	}

	var req struct {
		Op    string      `json:"op"`
		Key   string      `json:"key"`
		Value interface{} `json:"value"`
	}
	if err := app.DecodeJSON(r, &req); err != nil {
		app.RespondError(w, http.StatusBadRequest, "Invalid JSON")
		return
	}

	storeMu.Lock()
	defer storeMu.Unlock()
	key := storeKey(slug, acc.ID)

	switch req.Op {
	case "set":
		if req.Key == "" {
			app.RespondError(w, http.StatusBadRequest, "Key is required")
			return
		}
		store := loadStore(key)
		if len(store) >= MaxStoreKeys && store[req.Key] == nil {
			app.RespondError(w, http.StatusBadRequest, "Maximum 100 keys per app")
			return
		}
		valBytes, _ := json.Marshal(req.Value)
		if len(valBytes) > MaxStoreValueSize {
			app.RespondError(w, http.StatusBadRequest, "Value exceeds 64KB limit")
			return
		}
		store[req.Key] = req.Value
		data.SaveJSON(key, store)
		app.RespondJSON(w, map[string]string{"status": "ok"})

	case "get":
		store := loadStore(key)
		val := store[req.Key]
		app.RespondJSON(w, map[string]interface{}{"result": val})

	case "del":
		store := loadStore(key)
		delete(store, req.Key)
		data.SaveJSON(key, store)
		app.RespondJSON(w, map[string]string{"status": "ok"})

	case "keys":
		store := loadStore(key)
		keys := make([]string, 0, len(store))
		for k := range store {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		app.RespondJSON(w, map[string]interface{}{"result": keys})

	default:
		app.RespondError(w, http.StatusBadRequest, "Invalid operation. Use set, get, del, or keys")
	}
}

// GetApp returns an app by slug.
func GetApp(slug string) *App {
	mutex.RLock()
	defer mutex.RUnlock()
	return apps[slug]
}

// UpdateApp updates an existing app's fields. Only non-empty values are applied.
// Returns the updated app or an error.
func UpdateApp(slug, name, description, tags, html, icon string, price int) (*App, error) {
	if err := checkAppSafety(name, description, tags, html, icon); err != nil {
		return nil, err
	}
	if issues := runtimeIssues(html); len(issues) > 0 {
		return nil, fmt.Errorf("app cannot run: %s", strings.Join(issues, "; "))
	}
	mutex.Lock()
	a, ok := apps[slug]
	if !ok {
		mutex.Unlock()
		return nil, fmt.Errorf("app not found")
	}
	changed := (html != "" && html != a.HTML) || (name != "" && name != a.Name)
	if name != "" {
		a.Name = name
	}
	if description != "" {
		a.Description = description
	}
	if tags != "" {
		a.Tags = tags
	}
	if icon != "" {
		a.Icon = icon
	}
	if html != "" {
		if len(html) > MaxHTMLSize {
			mutex.Unlock()
			return nil, fmt.Errorf("HTML content exceeds 256KB limit")
		}
		a.HTML = html
	}
	if price >= 0 && a.Cents == 0 {
		if price > 1000 {
			price = 1000
		}
		a.Price = price
		if price > 0 {
			a.Unlisted = false
		}
	}
	if changed {
		snapshotVersion(a, "")
	}
	a.UpdatedAt = time.Now()
	moderation := *a
	mutex.Unlock()

	save()
	if moderation.Public {
		publishModerationReference(moderation)
	}
	return a, nil
}

// UpdateAppOwned updates an app only when accountID owns it. This is the
// agent/MCP-safe entry point: ownership is bound to the authenticated caller,
// never to a model-supplied value. Guests (empty accountID) are rejected.
func UpdateAppOwned(accountID, slug, name, description, tags, html, icon string, price int) (*App, error) {
	if accountID == "" {
		return nil, fmt.Errorf("authentication required")
	}
	mutex.RLock()
	a, ok := apps[slug]
	owner := ""
	if ok {
		owner = a.AuthorID
	}
	mutex.RUnlock()
	if !ok {
		return nil, fmt.Errorf("app not found")
	}
	if owner != accountID {
		return nil, fmt.Errorf("not authorized to edit this app")
	}
	return UpdateApp(slug, name, description, tags, html, icon, price)
}

// AuthorNameFor resolves an account id to a display name for app attribution.
// Bound server-side (set by main.go) so the author label comes from the
// authenticated account, never from model input. Defaults to the id.
var AuthorNameFor = func(accountID string) string { return accountID }

// Public returns all public apps sorted by installs.
func Public() []*App {
	mutex.RLock()
	defer mutex.RUnlock()
	return publicLocked()
}

func PublicAppNames() []string {
	mutex.RLock()
	defer mutex.RUnlock()
	var names []string
	for _, a := range publicLocked() {
		names = append(names, a.Name+" "+a.Slug)
	}
	return names
}

func publicLocked() []*App {

	var list []*App
	for _, a := range apps {
		if !catalogueVisible(a) || a.Official || duplicateXYZLocked(a) {
			continue
		}
		// Hide apps from banned users and flagged apps.
		if auth.IsBanned(a.AuthorID) || flag.IsHidden("app", a.Slug) {
			continue
		}
		list = append(list, a)
	}
	sortForDirectory(list)
	return list
}

// ByAuthor returns all public apps by a given author ID, sorted by name.
func ByAuthor(authorID string) []*App {
	mutex.RLock()
	defer mutex.RUnlock()

	var list []*App
	for _, a := range apps {
		if a.AuthorID == authorID && catalogueVisible(a) && !duplicateXYZLocked(a) {
			list = append(list, a)
		}
	}
	sort.Slice(list, func(i, j int) bool {
		return list[i].Name < list[j].Name
	})
	return list
}

// OwnedBy is every app an account owns, public or not, sorted by name.
//
// ByAuthor above is the directory's view and takes only the public ones — that
// is what a profile shows. This is the owner's own view, which has to include
// the ones nobody else can see: an app kept private is still one you can put on
// your own site. See handleEmbed.
func OwnedBy(authorID string) []*App {
	mutex.RLock()
	defer mutex.RUnlock()

	var list []*App
	for _, a := range apps {
		if a.AuthorID == authorID {
			list = append(list, a)
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	return list
}

// ExportOwnedBy returns a deep snapshot of every app an account owns. App
// edits mutate nested versions and framework specs under mutex, so account
// export must not serialize the live pointers after releasing it.
func ExportOwnedBy(authorID string) ([]App, error) {
	mutex.RLock()
	var selected []*App
	for _, current := range apps {
		if current.AuthorID == authorID {
			selected = append(selected, current)
		}
	}
	data, err := json.Marshal(selected)
	mutex.RUnlock()
	if err != nil {
		return nil, err
	}
	var out []App
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// ExportStores visits the legacy key-value state used by mu.store for one
// account, one app at a time. The owner is encoded in the file name; exact
// matching prevents another account's state from entering the archive.
func ExportStores(owner string, visit func(slug string, store map[string]interface{}) error) error {
	if owner == "" {
		return fmt.Errorf("authentication required")
	}
	storeMu.Lock()
	defer storeMu.Unlock()
	keys, err := data.WalkKeys("apps")
	if err != nil {
		return err
	}
	for _, key := range keys {
		parts := strings.Split(key, "/")
		if len(parts) != 3 || parts[0] != "apps" || !slugRe.MatchString(parts[1]) || parts[2] != owner+".json" {
			continue
		}
		content, err := data.LoadFile(key)
		if err != nil {
			return err
		}
		var store map[string]interface{}
		if err := json.Unmarshal(content, &store); err != nil {
			return fmt.Errorf("app %s has invalid stored data: %w", parts[1], err)
		}
		if err := visit(parts[1], store); err != nil {
			return err
		}
	}
	return nil
}

// SearchApps searches for apps by query string.
func SearchApps(query string) []*App {
	query = normalizeAppSearch(query)
	mutex.RLock()
	defer mutex.RUnlock()

	var results []*App
	for _, a := range apps {
		if !catalogueVisible(a) || a.Official || duplicateXYZLocked(a) {
			continue
		}
		if strings.Contains(normalizeAppSearch(a.Name+" "+a.Slug+" "+a.Description+" "+a.Tags), query) {
			results = append(results, a)
		}
	}
	sort.Slice(results, func(i, j int) bool {
		return results[i].Installs > results[j].Installs
	})
	return results
}

// loadStore loads the key-value store for an app+user combination.
func loadStore(key string) map[string]interface{} {
	b, err := data.LoadFile(key)
	if err != nil {
		return make(map[string]interface{})
	}
	var store map[string]interface{}
	if err := json.Unmarshal(b, &store); err != nil {
		return make(map[string]interface{})
	}
	return store
}

// splitTags splits a comma-separated tags string into trimmed, non-empty tags.
func splitTags(tags string) []string {
	var result []string
	for _, t := range strings.Split(tags, ",") {
		t = strings.TrimSpace(t)
		if t != "" {
			result = append(result, t)
		}
	}
	return result
}

// hasTag returns true if the comma-separated tags string contains the given tag (case-insensitive).
func hasTag(tags, tag string) bool {
	for _, t := range splitTags(tags) {
		if strings.EqualFold(t, tag) {
			return true
		}
	}
	return false
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

// SDK JavaScript served at /apps/sdk.js

// DeleteAppsByAuthor removes all apps by a user.
func DeleteAppsByAuthor(authorID string) {
	mutex.Lock()
	for slug, a := range apps {
		if a.AuthorID == authorID {
			delete(apps, slug)
		}
	}
	mutex.Unlock()
	save()
}

// repairSlug is the address an app gets when it loaded without one.
//
// Its own function so the rule can be tested without a file on disk, and so
// there is one answer rather than one per caller that notices the problem.
func repairSlug(a *App) string {
	s := slugify(a.Name)
	if s == "" {
		return "app-" + a.ID
	}
	if len(s) < 3 {
		return "app-" + s
	}
	return s
}
