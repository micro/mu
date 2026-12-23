package apps

import (
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/flag"
)

type directoryView struct{ query, scope, tag, pricing, order, category string }

// Search is independent of letter case and accepts common slug/title spelling
// variants, including "3D", "3-d" and "3 D". Keep other word breaks.
var dimensionSearch = regexp.MustCompile(`\b([0-9]+) +([a-z])\b`)
var appSearchSeparators = strings.NewReplacer("-", " ", "_", " ")

func normalizeAppSearch(s string) string {
	s = strings.ToLower(appSearchSeparators.Replace(s))
	return dimensionSearch.ReplaceAllString(strings.Join(strings.Fields(s), " "), "$1$2")
}

// IsKids reports whether the app is tagged for the Kids category.
func (a *App) IsKids() bool { return hasTag(a.Tags, "kids") }

// IsUtility reports whether the catalogue tags mark a small utility. Kids
// activities keep their existing category even when also tagged as utilities.
func (a *App) IsUtility() bool {
	return !a.IsKids() && (hasTag(a.Tags, "utilities") || hasTag(a.Tags, "utility"))
}

func directoryApps(list []*App, owner string, v directoryView) []*App {
	query := normalizeAppSearch(v.query)
	out := make([]*App, 0, len(list))
	for _, a := range list {
		if a.Official || (!catalogueVisible(a) && (v.scope != "mine" || owner == "" || a.AuthorID != owner)) {
			continue
		}
		switch v.category {
		case "kids":
			if !a.IsKids() {
				continue
			}
		case "utilities":
			if !a.IsUtility() {
				continue
			}
		default:
			// Keep legacy Other links and explicit searches, tags and owned
			// app lists useful. The ordinary catalogue excludes utilities.
			if v.category == "other" && a.IsKids() {
				continue
			}
			if query == "" && v.tag == "" && v.scope != "mine" && v.pricing != "included" && a.IsUtility() {
				continue
			}
		}
		if v.scope == "mine" && (owner == "" || a.AuthorID != owner) {
			continue
		}
		if v.scope == "community" && a.AuthorID == owner {
			continue
		}
		if v.tag != "" && !hasTag(a.Tags, v.tag) {
			continue
		}
		if v.pricing == "included" && !a.bundleEligible() {
			continue
		}
		if v.pricing == "free" && (a.paid() || a.offersItems()) || v.pricing == "paid" && !a.paid() && !a.offersItems() {
			continue
		}
		if query != "" && !strings.Contains(normalizeAppSearch(a.Name+" "+a.Slug+" "+a.Description+" "+a.Tags+" "+a.Author), query) {
			continue
		}
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		switch v.order {
		case "name":
			if strings.ToLower(a.Name) != strings.ToLower(b.Name) {
				return strings.ToLower(a.Name) < strings.ToLower(b.Name)
			}
		case "newest":
			if !a.CreatedAt.Equal(b.CreatedAt) {
				return a.CreatedAt.After(b.CreatedAt)
			}
		case "popular":
			if a.Installs != b.Installs {
				return a.Installs > b.Installs
			}
		default:
			if !a.UpdatedAt.Equal(b.UpdatedAt) {
				return a.UpdatedAt.After(b.UpdatedAt)
			}
		}
		return a.Slug < b.Slug
	})
	return out
}

func appDirectory(w http.ResponseWriter, r *http.Request, list []*App, viewer *auth.Account) {
	if r.Method != "GET" && r.Method != "POST" {
		app.MethodNotAllowed(w, r)
		return
	}
	if r.Method == "POST" {
		r.Body = http.MaxBytesReader(w, r.Body, 16384)
		if err := r.ParseForm(); err != nil {
			http.Error(w, "Invalid filters", 400)
			return
		}
		if !auth.StrictCSRF(r) {
			http.Error(w, "Reload the page and try again", 403)
			return
		}
		// A filter-only submission must not become a POST history entry.
		// Keep typed searches in the body, but make ordinary views reloadable.
		if strings.TrimSpace(r.PostFormValue("q")) == "" {
			values := url.Values{}
			for _, key := range []string{"category", "scope", "tag", "pricing", "sort", "author"} {
				if value := strings.TrimSpace(r.PostFormValue(key)); value != "" {
					values.Set(key, value)
				}
			}
			target := "/apps"
			if query := values.Encode(); query != "" {
				target += "?" + query
			}
			http.Redirect(w, r, target, http.StatusSeeOther)
			return
		}
	}
	auth.SetCSRFCookie(w, r)
	owner := ""
	admin := false
	if viewer != nil {
		owner = viewer.ID
		admin = viewer.Admin
	}
	field := func(k string) string {
		if r.Method == "POST" {
			return strings.TrimSpace(r.PostFormValue(k))
		}
		return r.URL.Query().Get(k)
	}
	v := directoryView{category: field("category"), scope: field("scope"), tag: field("tag"), pricing: field("pricing"), order: field("sort")}
	// Text searches belong in the request body, never browsing history or URLs.
	if r.Method == "POST" {
		v.query = strings.TrimSpace(r.PostFormValue("q"))
	}
	selectHTML := func(label, name, value string, options [][2]string) string {
		var b strings.Builder
		fmt.Fprintf(&b, `<label class="field-label"><span class="sr-only">%s</span><select name="%s" data-app-sort>`, html.EscapeString(label), name)
		for _, o := range options {
			selected := ""
			if o[0] == value {
				selected = ` selected`
			}
			fmt.Fprintf(&b, `<option value="%s"%s>%s</option>`, html.EscapeString(o[0]), selected, html.EscapeString(o[1]))
		}
		b.WriteString(`</select></label>`)
		return b.String()
	}
	actions := ""
	if owner != "" {
		actions = app.PageControls("", app.AppViews("explore"), `<div class="form-actions">`+app.TextLink("App catalogue", "/apps/-/catalog")+`</div>`)
	}
	var search strings.Builder
	fmt.Fprintf(&search, `<div class="search-bar"><input type="search" name="q" value="%s" placeholder="Search apps" aria-label="Search apps"><button type="submit">Search</button></div>`, html.EscapeString(v.query))
	var filters strings.Builder
	filters.WriteString(`<div class="app-directory-toolbar"><div class="form-actions view-switch" role="group" aria-label="App categories">`)
	for _, category := range [][2]string{{"", "All categories"}, {"kids", "Kids"}, {"utilities", "Utilities"}} {
		fmt.Fprintf(&filters, `<button type="submit" name="category" value="%s" aria-pressed="%t">%s</button>`, category[0], category[0] == v.category || category[0] == "" && v.category == "other", category[1])
	}
	filters.WriteString(`</div><div class="app-directory-sort">` + selectHTML("Sort apps", "sort", v.order, [][2]string{{"", "Recently updated"}, {"name", "Name A–Z"}, {"newest", "Newest created"}, {"popular", "Most launched"}}) + `<noscript><button type="submit">Apply sort</button></noscript></div></div>`)
	var b strings.Builder
	// Submit category buttons before the fallback hidden field: PostFormValue
	// chooses the clicked category while ordinary search/apply keeps selection.
	b.WriteString(actions + `<form method="POST" action="/apps" class="form app-directory-form">` + app.CSRFField(auth.CSRFToken(r)) + app.CollectionControls(search.String(), "", filters.String()))
	for _, key := range []string{"author", "scope", "tag", "pricing"} {
		if value := field(key); value != "" {
			fmt.Fprintf(&b, `<input type="hidden" name="%s" value="%s">`, key, html.EscapeString(value))
		}
	}
	fmt.Fprintf(&b, `<input type="hidden" name="category" value="%s"></form>`, html.EscapeString(v.category))
	if v.category == "kids" && owner == "" {
		kidsPath := "/?view=kids"
		b.WriteString(`<p>Small apps for learning and play. <a href="` + kidsPath + `">Open Kids space</a>.</p>`)
	}
	var shortcutIDs []string
	var shortcutErr error
	if owner != "" {
		shortcutIDs, shortcutErr = readHomeShortcuts(owner)
	}
	if v.pricing == "included" {
		b.WriteString(`<p>Included with a monthly plan · <a href="/apps">All apps</a></p>`)
	}
	shown := directoryApps(list, owner, v)
	fmt.Fprintf(&b, `<p class="text-muted">%d apps</p>`, len(shown))
	if len(shown) == 0 {
		if len(list) == 0 {
			b.WriteString(`<div class="record-card"><p>No apps available yet.</p></div>`)
		} else {
			b.WriteString(`<div class="record-card"><p>No apps match these filters.</p><a href="/apps">Browse apps</a></div>`)
		}
	} else {
		b.WriteString(`<div class="card-grid app-directory-grid">`)
		price := listingPrice(owner)
		for _, a := range shown {
			slug := html.EscapeString(a.Slug)
			openSlug := html.EscapeString(shareSlug(a.Slug))
			fmt.Fprintf(&b, `<article class="record-card app-directory-card"><div class="directory-heading app-listing-head"><img src="/apps/%s/icon.svg?v=%d" width="32" height="32" class="directory-icon" alt="">%s</div><h2 class="m-0"><a href="/apps/%s">%s</a></h2>%s<div class="metadata-row">`, slug, a.UpdatedAt.Unix(), ListingLabels(a.visibilityLabel(), price(a)), openSlug, html.EscapeString(a.Name), appDescription(a.Description))
			if a.AuthorID == owner {
				b.WriteString(`<span>Yours</span>`)
			} else {
				fmt.Fprintf(&b, `<span>by %s</span>`, html.EscapeString(a.Author))
			}
			if !a.UpdatedAt.IsZero() {
				fmt.Fprintf(&b, `<span>Updated <time datetime="%s">%s</time></span>`, a.UpdatedAt.Format("2006-01-02"), a.UpdatedAt.Format("2 Jan 2006"))
			}
			b.WriteString(`</div>`)
			fmt.Fprintf(&b, `<div class="form-actions"><a class="btn" href="/apps/%s">Open</a>`, openSlug)
			if shortcutErr == nil {
				b.WriteString(shortcutControl(a, owner, shortcutIDs, auth.CSRFToken(r), "explore"))
			}
			fmt.Fprintf(&b, `%s<details class="action-menu record-actions-menu"><summary class="mini-btn" aria-label="Actions for %s">⋯</summary><div class="action-menu-items">`, deviceInstall(a), html.EscapeString(a.Name))
			if owner != "" && !isManagedXYZ(a) && (owner == a.AuthorID || admin) {
				fmt.Fprintf(&b, `<a class="menu-item" href="/apps/%s/edit">Edit</a>`, slug)
				if owner == a.AuthorID {
					fmt.Fprintf(&b, `<a class="menu-item" href="/apps/%s/share">Share</a>`, slug)
				}
			}
			fmt.Fprintf(&b, `<a class="menu-item" href="/apps/%s/embed">Embed</a>`, slug)
			if owner != "" && !isManagedXYZ(a) && (owner == a.AuthorID || admin) {
				b.WriteString(deleteLink(a.Slug, " menu-item"))
			}
			if owner != a.AuthorID {
				b.WriteString(app.ItemControlItems(owner, admin, "app", a.Slug, a.AuthorID, "", ""))
			}
			b.WriteString(`</div></details></div></article>`)
		}
		b.WriteString(`</div>`)
	}
	body := b.String()
	if viewer == nil {
		body = app.PublicHub("Apps", `<section class="guest-welcome mb-4"><h1>Apps</h1><p>Browse publicly shared apps for learning, play and everyday tasks. Apps you create are private by default.</p></section>`+body)
	}
	app.Respond(w, r, app.Response{Title: "Apps", Description: "Your tools and activities", HTML: body})
}

// appDescription keeps short summaries compact and offers the full text only when truncated.
func appDescription(description string) string {
	text := strings.Join(strings.Fields(description), " ")
	chars := []rune(text)
	if len(chars) <= 160 {
		return `<p class="app-description text-secondary">` + html.EscapeString(text) + `</p>`
	}
	preview := string(chars[:160])
	if end := strings.LastIndex(preview, " "); end >= 100 {
		preview = preview[:end]
	}
	return `<p class="app-description text-secondary"><span>` + html.EscapeString(preview) + `</span>… <button type="button" class="app-description-more" data-app-description="` + html.EscapeString(description) + `">More</button></p>`
}

func (a *App) visibilityLabel() string {
	if a.Unlisted {
		return "Unlisted"
	}
	if a.Public {
		if flag.IsHidden("app", a.Slug) {
			return "Hidden"
		}
		if !catalogueVisible(a) {
			return "Pending review"
		}
		return "Public"
	}
	return "Private"
}

// ListingLabels keeps access and cost independent in the directory and Studio.
func ListingLabels(visibility, price string) string {
	if visibility != "Public" && visibility != "Unlisted" && visibility != "Private" && visibility != "Pending review" && visibility != "Hidden" {
		visibility = "Private"
	}
	kind := "paid"
	switch price {
	case "Free", "":
		kind = "free"
		price = "Free"
	case "Free with paid items":
		kind = "items"
	default:
		price = "Paid · " + price
	}
	return `<div class="app-labels"><span class="app-label app-label-` + strings.ReplaceAll(strings.ToLower(visibility), " ", "-") + `">` + visibility + `</span><span class="app-label app-label-` + kind + `">` + html.EscapeString(price) + `</span></div>`
}
