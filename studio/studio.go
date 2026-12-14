// Package studio provides the signed-in workspace for creating apps and agents.
package studio

import (
	"html"
	"net/http"
	"net/url"
	"strings"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/service"
	"mu/service/apps"
)

func Handler(w http.ResponseWriter, r *http.Request) {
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
	if r.URL.Query().Get("view") == "builds" {
		var history apps.BuildsResponse
		err := (apps.Server{}).Builds(service.WithAccount(r.Context(), acc.ID), &apps.CollectionRequest{}, &history)
		body := buildHistory(history.Items)
		if err != nil {
			body = `<p>Build history is unavailable. <a href="/studio?view=builds">Refresh</a></p>`
		}
		app.Respond(w, r, app.Response{Title: "Studio", HTML: tabs("builds") + body})
		return
	}
	body := tabs("create") + `<div class="section-body">
<section class="record-card"><h2>Build an app</h2>` + apps.BuildForm(r, acc) + `</section>
<section class="record-card"><h2>Create an agent</h2>
<p>Give your agent instructions and choose the services it can use.</p>
<div class="form-actions"><a class="btn" href="/agent/new">New agent</a><a href="/services">Explore services</a></div></section>
<p>Find saved apps and agents in <a href="/apps">Apps</a> and <a href="/agents">Agents</a>.</p>
</div>`
	app.Respond(w, r, app.Response{Title: "Studio", HTML: body})
}

func tabs(active string) string {
	return app.ViewNavigation("Studio views", active, []app.ViewLink{
		{Key: "create", Label: "Create", URL: "/studio"},
		{Key: "builds", Label: "My builds", URL: "/studio?view=builds"},
	}, false)
}

func buildHistory(items []apps.BuildStatusResponse) string {
	var b strings.Builder
	b.WriteString(`<section id="builds" class="record-card"><div class="section-card-head"><h2>My builds</h2><a href="/studio?view=builds">Refresh</a></div>`)
	if len(items) == 0 {
		b.WriteString(`<p>Your builds will appear here. You can leave Studio and come back at any time.</p>`)
	}
	for i, item := range items {
		if i == 3 {
			b.WriteString(`<details><summary>Earlier builds</summary>`)
		}
		state, action := "Building", "View progress"
		switch item.State {
		case "queued":
			state = "Queued"
		case "failed":
			state, action = "Failed", "Review build"
		case "complete":
			state, action = "Ready", "Open app"
		}
		title := []rune(strings.Join(strings.Fields(item.Prompt), " "))
		if len(title) > 90 {
			title = append(title[:90], '…')
		}
		if len(title) == 0 {
			title = []rune("App build")
		}
		link := "/apps/builds/" + html.EscapeString(url.PathEscape(item.ID))
		b.WriteString(`<p><a class="record-title" href="` + link + `">` + html.EscapeString(string(title)) + `</a><br>` + state + ` · ` + app.TimeAgo(item.Updated) + ` · <a href="` + link + `">` + action + `</a></p>`)
	}
	if len(items) > 3 {
		b.WriteString(`</details>`)
	}
	b.WriteString(`<p class="text-muted">Studio sends the result to your Inbox. <a href="/account">Manage device notifications</a></p></section>`)
	return b.String()
}
