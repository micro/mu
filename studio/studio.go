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
	ctx := service.WithAccount(r.Context(), acc.ID)
	switch r.URL.Query().Get("view") {
	case "apps":
		var saved apps.CollectionResponse
		err := (apps.Server{}).Collection(ctx, &apps.CollectionRequest{}, &saved)
		body := myApps(saved.Items)
		if err != nil {
			body = `<p>Your apps are unavailable. <a href="/studio?view=apps">Refresh</a></p>`
		}
		app.Respond(w, r, app.Response{Title: "Studio", HTML: tabs("apps") + body})
		return
	case "builds":
		var history apps.BuildsResponse
		err := (apps.Server{}).Builds(ctx, &apps.CollectionRequest{}, &history)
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
<p>Building with another assistant? <a href="/developers">Connect to Micro</a> and save your work to <a href="/studio?view=apps">My apps</a>.</p>
</div>`
	app.Respond(w, r, app.Response{Title: "Studio", HTML: body})
}

func tabs(active string) string {
	return app.ViewNavigation("Studio views", active, []app.ViewLink{
		{Key: "create", Label: "Create", URL: "/studio"},
		{Key: "builds", Label: "My builds", URL: "/studio?view=builds"},
		{Key: "apps", Label: "My apps", URL: "/studio?view=apps"},
	}, false)
}

func buildHistory(items []apps.BuildStatusResponse) string {
	var b strings.Builder
	b.WriteString(`<section id="builds" class="record-card"><div class="section-card-head"><h2>My builds</h2><a href="/studio?view=builds">Refresh</a></div>`)
	if len(items) == 0 {
		b.WriteString(`<p>Your builds will appear here. You can leave Studio and come back at any time.</p>`)
	}
	for _, item := range items {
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
		if item.State == "complete" && strings.HasPrefix(item.URL, "/apps/") {
			link = html.EscapeString(item.URL)
		}
		b.WriteString(`<div class="list-row"><div class="grow"><a class="record-title" href="` + link + `">` + html.EscapeString(string(title)) + `</a><div class="text-muted text-sm">` + state + ` · ` + app.TimeAgo(item.Updated) + `</div></div><a href="` + link + `">` + action + `</a></div>`)
	}
	b.WriteString(`<p class="text-muted">Studio sends the result to your Inbox. <a href="/account">Manage device notifications</a></p></section>`)
	return b.String()
}

func myApps(items []apps.SavedApp) string {
	var b strings.Builder
	b.WriteString(`<section class="record-card" id="my-apps"><h2>My apps</h2>`)
	if len(items) == 0 {
		b.WriteString(`<p><a href="/studio">Create an app</a> or save one from a connected assistant.</p>`)
	}
	for _, item := range items {
		link := "/apps/" + html.EscapeString(url.PathEscape(item.Slug))
		b.WriteString(`<div class="list-row"><div class="grow"><a class="record-title" href="` + link + `">` + html.EscapeString(item.Name) + `</a><div class="text-muted text-sm">Updated ` + app.TimeAgo(item.Updated) + `</div></div><div class="form-actions"><a href="` + link + `/edit">Edit</a><a href="` + link + `/versions">Versions</a><a href="` + link + `/share">Share</a></div></div>`)
	}
	b.WriteString(`</section>`)
	return b.String()
}
