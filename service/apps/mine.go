package apps

import (
	"html"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/service"
)

// Manual HTML authoring and package import remain operator-only.
func appCreation(admin, mine bool) string {
	target := "/studio?view=new-app"
	extra := ""
	if admin && mine {
		extra = app.TextLink("Import app", "/apps/-/install")
	}
	return `<div class="form-actions">` + app.ActionLink(target, "New app") + extra + `</div>`
}

// MyAppsHandler reads the existing account-owned collection. External packages
// installed on this account and apps created by Micro are the same app records.
// Pinning a public app is a shortcut, not ownership.
func MyAppsHandler(w http.ResponseWriter, r *http.Request) {
	_, acc, err := auth.RequireSession(r)
	if err != nil {
		app.RedirectToLogin(w, r)
		return
	}
	if r.Method != http.MethodGet {
		app.MethodNotAllowed(w, r)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	auth.SetCSRFCookie(w, r)
	var collection CollectionResponse
	if err := (Server{}).Collection(service.WithAccount(r.Context(), acc.ID), &CollectionRequest{}, &collection); err != nil {
		app.Error(w, r, http.StatusServiceUnavailable, "Your apps could not be loaded. Please try again.")
		return
	}
	actions := appCreation(acc.Admin, true)
	var b strings.Builder
	b.WriteString(app.PageControls("Apps you own, including imported and generated apps.", app.AppViews("mine"), actions))
	if len(collection.Items) == 0 {
		b.WriteString(`<p class="text-muted">Your apps will appear here.</p>`)
	}
	shortcutIDs, shortcutErr := readHomeShortcuts(acc.ID)
	sort.SliceStable(collection.Items, func(i, j int) bool {
		return strings.ToLower(collection.Items[i].Name) < strings.ToLower(collection.Items[j].Name)
	})
	pager := app.Paginate(r, len(collection.Items), 25)
	b.WriteString(`<div class="card-grid app-directory-grid">`)
	for _, a := range collection.Items[pager.From:pager.To] {
		slug := html.EscapeString(url.PathEscape(a.Slug))
		href := "/apps/" + slug
		shortcut := ""
		if record, ok := homeShortcutApp(a.Slug, acc.ID); ok && shortcutErr == nil {
			shortcut = shortcutControl(&record, acc.ID, shortcutIDs, auth.CSRFToken(r), "mine")
		}
		b.WriteString(`<article class="record-card app-directory-card"><div class="directory-heading app-listing-head"><img src="` + href + `/icon.svg?v=` + strconv.FormatInt(a.Updated.Unix(), 10) + `" width="32" height="32" class="directory-icon" alt="">` + ListingLabels(a.Visibility, a.Pricing) + `</div><h2 class="m-0"><a href="` + href + `">` + html.EscapeString(a.Name) + `</a></h2>` + DescriptionHTML(a.Description) + `<p class="text-muted">Updated ` + html.EscapeString(app.TimeAgo(a.Updated)) + `</p><div class="form-actions"><a class="btn" href="` + href + `">Open</a>` + shortcut + `<form method="POST" action="/home/apps">` + app.CSRFField(auth.CSRFToken(r)) + `<input type="hidden" name="slug" value="` + html.EscapeString(a.Slug) + `"><button>Continue with Micro</button></form></div></article>`)
	}
	b.WriteString(`</div>` + pager.Nav("/apps?view=mine"))
	app.Respond(w, r, app.Response{Title: "My apps", HTML: b.String(), Data: collection})
}
