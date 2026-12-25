// SPDX-License-Identifier: AGPL-3.0-only
package search

import (
	"html"
	"net/http"
	"strings"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/service"
)

func Handler(w http.ResponseWriter, r *http.Request) {
	// Preserve old /search?q= public web-search links. Personal searches only
	// use POST, never query parameters, including when filtering by kind.
	if r.Method == http.MethodGet && r.URL.RawQuery != "" {
		http.Redirect(w, r, "/web?"+r.URL.RawQuery, http.StatusSeeOther)
		return
	}
	// Personal browser search is not a second API door for restricted tokens.
	if r.Header.Get("Authorization") != "" || r.Header.Get("X-Micro-Token") != "" {
		app.Forbidden(w, r, "Use the authenticated Search API.")
		return
	}
	sess, acc, err := auth.RequireSession(r)
	if err != nil || sess.Type != "account" {
		app.RedirectToLogin(w, r)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	auth.SetCSRFCookie(w, r)
	req := FindRequest{}
	rsp := FindResponse{Results: []*Result{}}
	switch r.Method {
	case http.MethodGet:
	case http.MethodPost:
		r.Body = http.MaxBytesReader(w, r.Body, 8192)
		if r.ParseForm() != nil || !auth.StrictCSRF(r) {
			app.Forbidden(w, r, "Reopen Search and try again.")
			return
		}
		req.Query = strings.TrimSpace(r.PostForm.Get("q"))
		req.Kind = r.PostForm.Get("kind")
		if req.Query != "" {
			if err := (Server{}).Find(service.WithAccount(r.Context(), acc.ID), &req, &rsp); err != nil {
				app.BadRequest(w, r, err.Error())
				return
			}
		}
	default:
		app.MethodNotAllowed(w, r)
		return
	}
	if app.WantsJSON(r) {
		app.RespondJSON(w, rsp)
		return
	}
	var b strings.Builder
	b.WriteString(`<form class="filtered-search" role="search" method="POST" action="/search">` + app.CSRFField(auth.CSRFToken(r)) + `<div class="search-bar"><input type="search" name="q" aria-label="Search workspace" placeholder="Search workspace" value="` + html.EscapeString(req.Query) + `" maxlength="256" autofocus><button type="submit">Search</button></div><label class="filter-control">Search in<select name="kind"><option value="">Everything</option>`)
	for _, k := range kinds {
		selected := ""
		if k.key == req.Kind {
			selected = " selected"
		}
		b.WriteString(`<option value="` + k.key + `"` + selected + `>` + html.EscapeString(k.label) + `</option>`)
	}
	b.WriteString(`</select></label></form><a href="/web">Search the web</a>`)
	if req.Query != "" && len(rsp.Results) == 0 {
		b.WriteString(`<p class="text-muted">No matching records.</p>`)
	}
	prev := ""
	for _, hit := range rsp.Results {
		if hit.Kind != prev {
			if prev != "" {
				b.WriteString("</div>")
			}
			for _, k := range kinds {
				if k.key == hit.Kind {
					b.WriteString("<h2>" + html.EscapeString(k.label) + "</h2>")
					break
				}
			}
			b.WriteString(`<div class="collection-list">`)
			prev = hit.Kind
		}
		b.WriteString(`<div class="collection-item">`)
		if safeURL(hit.URL) {
			b.WriteString(`<a class="collection-title" href="` + html.EscapeString(hit.URL) + `">` + html.EscapeString(hit.Title) + `</a>`)
		} else {
			b.WriteString("<strong>" + html.EscapeString(hit.Title) + "</strong>")
		}
		if hit.Preview != "" {
			b.WriteString(`<div class="collection-preview">` + html.EscapeString(hit.Preview) + `</div>`)
		}
		b.WriteString("</div>")
	}
	if prev != "" {
		b.WriteString("</div>")
	}
	app.Respond(w, r, app.Response{Title: "Search", HTML: `<div class="page-stack">` + b.String() + "</div>"})
}
