package studio

import (
	"html"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/service/apps"
	"net/http"
	"net/url"
	"strings"
)

func reviewPage(w http.ResponseWriter, r *http.Request, acc *auth.Account) {
	item, checks, ok := apps.StudioReview(acc.ID, r.URL.Query().Get("slug"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	link := "/apps/" + html.EscapeString(url.PathEscape(item.Slug))
	var b strings.Builder
	b.WriteString(`<div class="page-stack"><a href="/studio">← Projects</a><section class="record-card section-stack"><h2>` + html.EscapeString(item.Name) + `</h2><p>` + html.EscapeString(item.Visibility+" · "+item.Pricing) + `</p><p>` + html.EscapeString(item.Description) + `</p><div class="form-actions"><a class="btn" target="_blank" rel="noopener" href="` + link + `">Preview app</a><details><summary>Manage</summary><div class="form-actions"><a href="` + link + `/edit">Edit source</a><a href="` + link + `/versions">Versions</a><a href="` + link + `/share">Sharing settings</a></div></details></div></section><section class="record-card section-stack"><h2>Release checks</h2>`)
	if len(item.ListingGaps) > 0 {
		b.WriteString("<p>Missing " + html.EscapeString(strings.Join(item.ListingGaps, ", ")) + "</p>")
	}
	if len(checks) == 0 {
		b.WriteString("<p>No known static issues found.</p>")
	}
	for _, c := range checks {
		b.WriteString("<p>" + html.EscapeString(c) + "</p>")
	}
	b.WriteString(`<p>Open the preview to test the main action, a narrow screen and a reload. Static checks do not run the app.</p><div class="form-actions">`)
	csrf := app.CSRFField(auth.CSRFToken(r))
	slug := `<input type="hidden" name="slug" value="` + html.EscapeString(item.Slug) + `">`
	b.WriteString(`<form method="post" action="/studio/continue">` + csrf + slug + `<button>Refine in Studio</button></form>`)
	if acc.Admin && item.ReleaseToken != "" {
		b.WriteString(`<form method="post" action="/studio?view=release">` + csrf + slug + `<input type="hidden" name="version" value="` + html.EscapeString(item.ReleaseToken) + `">`)
		if item.Visibility == "Pending review" {
			b.WriteString(`<button name="decision" value="draft">Return to draft</button>`)
		}
		b.WriteString(`<button class="btn" name="decision" value="publish">Publish now</button></form>`)
	}
	b.WriteString(`</div></section></div>`)
	app.Respond(w, r, app.Response{Title: "Studio", BodyClass: "studio-page", HTML: b.String()})
}
