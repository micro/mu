package home

import (
	"context"
	"fmt"
	"html"
	"mu/agent"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/result"
	"mu/internal/service"
	"mu/internal/thread"
	"mu/service/apps"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// AppsHandler is the personal collection, composed above the app service.
// Its service read is local metadata only: no model or external data fetch.
func AppsHandler(w http.ResponseWriter, r *http.Request) {
	_, acc, err := auth.RequireSession(r)
	if err != nil {
		app.RedirectToLogin(w, r)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		app.MethodNotAllowed(w, r)
		return
	}
	if r.Method == http.MethodGet {
		// The old URL remains a compatible entry point (including JSON clients).
		apps.MyAppsHandler(w, r)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	auth.SetCSRFCookie(w, r)
	ctx, cancel := context.WithTimeout(service.WithAccount(r.Context(), acc.ID), 5*time.Second)
	defer cancel()
	var collection apps.CollectionResponse
	if err := service.Call(ctx, "apps", "Apps.Collection", &apps.CollectionRequest{}, &collection); err != nil {
		app.Error(w, r, 503, "Your apps could not be loaded. Please try again.")
		return
	}
	if !auth.StrictCSRF(r) {
		app.Forbidden(w, r, "Invalid CSRF token")
		return
	}
	slug := r.FormValue("slug")
	for _, a := range collection.Items {
		if a.Slug != slug {
			continue
		}
		th := thread.Get(acc.ID, a.Source)
		if th == nil {
			th = thread.Open(acc.ID, thread.WebClient, "app:"+slug)
		}
		if th == nil {
			app.Error(w, r, 503, "Could not open the conversation")
			return
		}
		if len(thread.Messages(acc.ID, th.ID, 1)) == 0 {
			thread.Name(acc.ID, th.ID, a.Name)
			thread.Add(thread.Message{Account: acc.ID, Thread: th.ID, Role: thread.RoleAgent, Text: "What would you like to change in this app?", Ref: "app-context:" + slug, Results: []result.Item{{Kind: "app", ID: slug, Title: a.Name, URL: "/apps/" + slug}}})
		}
		if err := thread.Flush(); err != nil {
			app.Error(w, r, 503, "Could not save the conversation")
			return
		}
		target := agent.Path(acc.ID, th.Agent) + "?session=" + url.QueryEscape(th.ID)
		if th.Client != thread.WebClient {
			target = "/inbox?id=" + url.QueryEscape(th.ID)
		}
		http.Redirect(w, r, target, http.StatusSeeOther)
		return
	}
	app.NotFound(w, r, "App not found")
	return
}

// AppPage keeps public links and sandbox URLs stable.
func AppPage(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet && r.URL.Path == "/apps" && r.URL.Query().Get("view") == "kids" {
		if _, acc := auth.TrySession(r); acc == nil {
			http.Redirect(w, r, "/?view=kids", http.StatusSeeOther)
			return
		}
		http.Redirect(w, r, "/home?view=kids", http.StatusSeeOther)
		return
	}
	if r.Method == http.MethodGet && r.URL.Path == "/apps/generate" && !app.WantsJSON(r) {
		http.Redirect(w, r, "/studio?view=new-app", http.StatusSeeOther)
		return
	}
	apps.Handler(w, r)
}

func discoveryURL(signed bool, pricing string) string {
	path := "/?view=apps"
	if signed {
		path = "/home?view=apps"
	}
	if pricing == "free" || pricing == "paid" {
		path += "&pricing=" + pricing
	}
	return path
}

// appsView composes public discovery with the signed-in user's launcher.
// Keep search text out of URLs and out of the public assistant.
func appsView(w http.ResponseWriter, r *http.Request, acc *auth.Account) {
	w.Header().Set("Cache-Control", "private, no-store")
	query := ""
	if r.Method == http.MethodPost {
		r.Body = http.MaxBytesReader(w, r.Body, 16384)
		if r.ParseForm() != nil || !auth.StrictCSRF(r) {
			app.Forbidden(w, r, "Reload the page and try again.")
			return
		}
		query = strings.TrimSpace(r.PostForm.Get("q"))
	}
	auth.SetCSRFCookie(w, r)
	owner := ""
	signed := acc != nil
	base := discoveryURL(signed, "")
	pricing := r.URL.Query().Get("pricing")
	path := discoveryURL(signed, pricing)
	if path == base {
		pricing = ""
	}
	if signed {
		owner = acc.ID
	}
	items, mixed := apps.PublicListings(owner, query, pricing, "newest")
	items, category := browseApps(items, r.PostForm.Get("category"))
	filtered := query != "" || pricing != "" || category != ""
	var b strings.Builder
	if signed {
		b.WriteString(app.PageControls("", tabs("apps"), ""))
		if !filtered {
			b.WriteString(featuredApps(items))
			b.WriteString(personalApps(owner))
		}
		b.WriteString(`<h2 id="explore">Explore apps</h2>`)
	} else if !filtered {
		b.WriteString(featuredApps(items))
	}
	b.WriteString(`<form class="form app-directory-form" method="post" action="` + html.EscapeString(path) + `">` + app.CSRFField(auth.CSRFToken(r)) + `<div class="app-browse">` + categorySelect(category) + `<div class="search-bar"><input type="search" name="q" value="` + html.EscapeString(query) + `" placeholder="Search apps" aria-label="Search apps"><button type="submit">Search</button></div>`)
	b.WriteString(`</div></form>`)

	if mixed {
		b.WriteString(app.ViewNavigation("Browse apps", pricing, []app.ViewLink{{Key: "", Label: "All", URL: base}, {Key: "free", Label: "Free", URL: discoveryURL(signed, "free")}, {Key: "paid", Label: "Paid", URL: discoveryURL(signed, "paid")}}, true))
	} else if filtered {
		b.WriteString(app.ActionLink(base, "All apps"))
	}
	b.WriteString(discoveryCards(items, auth.CSRFToken(r), filtered))
	body := b.String()
	if !signed {
		body = publicView("apps", body)
	}
	app.Respond(w, r, app.Response{Title: "Apps", HTML: body})
}

func discoveryCards(items []apps.Listing, csrf string, filtered bool) string {
	if len(items) == 0 {
		return `<p class="text-muted">No apps found.</p>`
	}
	var b strings.Builder
	b.WriteString(`<div class="card-grid app-directory-grid mt-3">`)
	for _, item := range items {
		slug := html.EscapeString(url.PathEscape(item.Slug))
		link := "/apps/" + html.EscapeString(url.PathEscape(item.OpenSlug))
		fmt.Fprintf(&b, `<article class="record-card app-directory-card"><div class="directory-heading"><img class="directory-icon" src="/apps/%s/icon.svg?v=%d" width="32" height="32" alt=""><h2 class="m-0"><a href="%s">%s</a></h2></div>`, slug, item.Updated, link, html.EscapeString(item.Name))
		if item.Description != "" {
			b.WriteString(apps.DescriptionHTML(item.Description))
		}
		fmt.Fprintf(&b, `<div class="form-actions"><a class="btn" href="%s">Open</a><span class="text-muted">%s</span>`, link, html.EscapeString(item.Price))
		if item.CanPin {
			action, label := "add", "Pin"
			if item.Pinned {
				action, label = "remove", "Unpin"
			}
			// With shortcuts visible, let the server refresh them. In a filtered
			// view use the shared inline control to preserve the search results.
			attr := ""
			if filtered {
				attr = " data-home-shortcut-form"
			}
			fmt.Fprintf(&b, `<form method="post" action="/apps/%s/home"%s>%s<input type="hidden" name="return" value="home"><button class="btn btn-quiet" name="shortcut" value="%s">%s</button></form>`, slug, attr, app.CSRFField(csrf), action, label)
		}
		b.WriteString(`</div></article>`)
	}
	b.WriteString(`</div>`)
	return b.String()
}

func personalApps(owner string) string {
	shortcuts := app.SectionCard("home-apps", "Pinned", "", launcher(owner))
	recent := app.SectionCard("home-recent", "Recently opened", "", `<div data-home-recent data-apps-only class="recent-list"></div><p data-home-no-recent class="text-muted">Apps you open on this device will appear here.</p>`)
	actions := `<div class="form-actions">` + app.TextLink("All apps", "/apps") + app.TextLink("My apps", "/apps?view=mine") + `</div>`
	return `<div class="home-launcher"><div data-home-library><div class="home-launcher-main">` + shortcuts + actions + `</div><div class="home-widgets">` + recent + `</div></div></div>`
}
