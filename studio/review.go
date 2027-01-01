package studio

import (
	"fmt"
	"html"
	"mu/agent"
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
	csrf := app.CSRFField(auth.CSRFToken(r))
	active := "projects"
	if item.Visibility == "Pending review" {
		active = "review"
	}
	body := app.PageControls("", tabs(active), "") + `<div class="page-stack" data-studio-project="` + html.EscapeString(item.Slug) + `">` + decisions(item, acc.Admin, csrf, checks) + agent.ProjectComposer(acc.ID, item.Slug, item.Name) + projectActivity(r.Context(), acc.ID, item.Slug) + components(acc.ID, item, csrf) + `</div>`
	app.Respond(w, r, app.Response{Title: "Studio", BodyClass: "studio-page", HTML: body})
}

func decisions(item apps.SavedApp, admin bool, csrf string, checks []string) string {
	var b strings.Builder
	link := "/apps/" + html.EscapeString(url.PathEscape(item.Slug))
	pending := item.Visibility == "Pending review"
	slug := `<input type="hidden" name="slug" value="` + html.EscapeString(item.Slug) + `">`
	b.WriteString(`<section class="record-card section-stack"><div class="form-actions"><img width="48" height="48" alt="" src="` + link + `/icon.svg"><h2 class="grow">` + html.EscapeString(item.Name) + `</h2><a class="btn" target="_blank" rel="noopener" href="` + link + `">Preview app</a></div><p>` + html.EscapeString(item.Visibility+" · "+item.Pricing) + `</p><p>` + html.EscapeString(item.Description) + `</p>`)
	fmt.Fprintf(&b, `<p class="text-muted text-sm">Opens by others: %d · Credits earned: %d</p><div class="form-actions">`, item.Launches, item.Earnings)
	if admin && item.ReleaseToken != "" {
		label := "Publish"
		if pending {
			label = "Approve and publish"
		}
		b.WriteString(`<form class="form-actions" method="post" action="/studio?view=release">` + csrf + slug + `<input type="hidden" name="version" value="` + html.EscapeString(item.ReleaseToken) + `"><button class="btn" name="decision" value="publish">` + label + `</button></form>`)
	} else if pending && admin {
		b.WriteString(`<a href="/admin/flagged?reference=` + html.EscapeString(url.QueryEscape(item.Slug)) + `">Review moderation report</a>`)
	}
	if pending && admin && item.DraftToken != "" {
		b.WriteString(`<form class="form-actions" method="post" action="/studio?view=release">` + csrf + slug + `<input type="hidden" name="version" value="` + html.EscapeString(item.DraftToken) + `"><button name="decision" value="draft">Needs changes</button></form>`)
	} else if !admin || !pending {
		b.WriteString(`<a href="` + link + `/share">Sharing settings</a>`)
	}
	b.WriteString("</div>")
	if pending {
		if !admin {
			b.WriteString("<p>A server administrator must approve this version. Use sharing settings to make it private for changes.</p>")
		} else {
			if item.ReleaseToken == "" {
				b.WriteString("<p>Resolve the moderation report before approving this version.</p>")
			}
			b.WriteString("<p>Needs changes returns this version to a private draft.</p>")
		}
	}
	if len(item.ListingGaps) > 0 {
		b.WriteString("<p>Missing " + html.EscapeString(strings.Join(item.ListingGaps, ", ")) + "</p>")
	}
	for _, c := range checks {
		b.WriteString("<p>" + html.EscapeString(c) + "</p>")
	}
	if !pending {
		b.WriteString(`<div class="form-actions"><a href="` + link + `/edit">Edit source</a><a href="` + link + `/versions">Versions</a></div>`)
	}
	return b.String() + "</section>"
}
