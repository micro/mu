// Package studio introduces Studio and provides the workspace for creating apps and agents.
package studio

import (
	"html"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/quota"
	"mu/internal/service"
	"mu/service/apps"
)

func Handler(w http.ResponseWriter, r *http.Request) {
	_, acc, err := auth.RequireSession(r)
	if err != nil {
		if r.Method == http.MethodGet && !r.URL.Query().Has("view") && !r.URL.Query().Has("retry") {
			app.Respond(w, r, app.Response{Title: "Micro Studio", BodyClass: "studio-page", HTML: introduction()})
			return
		}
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
		app.Respond(w, r, app.Response{Title: "Studio", BodyClass: "studio-page", HTML: tabs("apps") + body})
		return
	case "builds":
		var history apps.BuildsResponse
		err := (apps.Server{}).Builds(ctx, &apps.CollectionRequest{}, &history)
		body := buildHistory(history.Items) + apps.BuildUpdates(r, acc.ID)
		if err != nil {
			body = `<p>Build history is unavailable. <a href="/studio?view=builds">Refresh</a></p>`
		}
		app.Respond(w, r, app.Response{Title: "Studio", BodyClass: "studio-page", HTML: tabs("builds") + body})
		return
	}
	body := tabs("create") + `<div class="page-stack studio-create">
<section class="record-card"><h2>Build an app</h2>` + apps.BuildForm(r, acc) + `</section>
` + showcase() + `
<section class="record-card"><h2>Create an agent</h2>
<p>Give your agent instructions and choose the services it can use.</p>
<div class="form-actions"><a class="btn" href="/agent/new">New agent</a><a href="/services">Explore services</a></div></section>

</div>`
	app.Respond(w, r, app.Response{Title: "Studio", BodyClass: "studio-page", HTML: body})
}

func introduction() string {
	price := "This instance does not charge for builds."
	if quota.Charging() {
		price = "Each AI build costs " + strconv.Itoa(quota.OperationCost(quota.OpAppBuild)) + " credits. Connected services may cost extra."
	}
	return `<div class="page-stack studio-create">
<section class="record-card"><h2>Build intelligent apps.</h2>
<p>Describe an idea in everyday language. Studio builds a private app you can run in your browser. Connect it to services and let Micro help with a specific task.</p>
<blockquote>Make a meal planner that suggests five dinners for two under £50, then lets me review the ingredients before adding them to my checklist.</blockquote>
<div class="form-actions"><a class="btn" href="/signup?redirect=%2Fstudio">Create an account</a><a href="/login?redirect=%2Fstudio">Sign in to Studio</a></div>
<p class="text-muted">` + price + ` <a href="/pricing">See pricing</a></p></section>
` + showcase() + `
<section class="record-card"><h2>Decide who can use it</h2>
<p>Keep your app private, send an unlisted link to friends or publish it in <a href="/apps">Apps</a>. Anyone can open a free shared app without an account. Online features may require sign-in.</p>
<h2>Build with your own tools</h2><p>Create an agent with instructions and access to selected services, or <a href="/developers#build-apps">connect another assistant</a> to save apps in Studio.</p></section></div>`
}

func showcase() string {
	link := "/apps?q=Meal+Planner"
	label := "Find Meal Planner"
	if slug := apps.PublicXYZSlug("meal-planner"); slug != "" {
		link = "/apps/" + url.PathEscape(slug)
		label = "Open Meal Planner"
	}
	return `<section class="record-card"><h2>See how Meal Planner works</h2>
<p>Plan a week by hand for free. Choose <strong>Help me plan</strong> to ask Micro for meal ideas based on your budget and the meals you’ve already added. Review the suggestions before saving. AI suggestions require sign-in and may use credits.</p>
<div class="form-actions"><a class="btn" href="` + html.EscapeString(link) + `">` + label + `</a></div></section>`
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
	b.WriteString(`</section>`)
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
