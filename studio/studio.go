// Package studio provides the composer for apps, agents and workflows.
package studio

import (
	"html"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/market"
	"mu/internal/quota"
	"mu/internal/service"
	"mu/service/apps"
)

func Handler(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("view") == "requests" {
		requestsHandler(w, r)
		return
	}
	_, acc, err := auth.RequireSession(r)
	if err != nil {
		if r.Method == http.MethodGet && !r.URL.Query().Has("view") && !r.URL.Query().Has("retry") {
			app.Respond(w, r, app.Response{Title: "Micro Studio", BodyClass: "studio-page", HTML: app.PublicHub("Studio", introduction(r))})
			return
		}
		app.RedirectToLogin(w, r)
		return
	}
	if r.URL.Query().Get("view") == "sales" {
		sales(w, r, acc.ID)
		return
	}
	if r.URL.Query().Get("view") == "agents" && r.URL.Query().Get("new") == "1" && r.Method == http.MethodPost {
		createAgent(w, r)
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
	case "agents":
		if r.URL.Query().Get("new") == "1" {
			if acc.Admin {
				http.Redirect(w, r, "/agent/new", http.StatusSeeOther)
				return
			}
			app.Respond(w, r, app.Response{Title: "New agent", BodyClass: "studio-page", HTML: agentEditor(r)})
			return
		}
		app.Respond(w, r, app.Response{Title: "Studio", BodyClass: "studio-page", HTML: tabs("agents") + agentsHTML(acc)})
		return
	case "workflows":
		app.Respond(w, r, app.Response{Title: "Studio", BodyClass: "studio-page", HTML: tabs("workflows") + workflowsHTML(acc.ID)})
		return
	case "original":
		apps.Original(w, r, acc.ID)
		return
	case "apps":
		var saved apps.CollectionResponse
		err := (apps.Server{}).Collection(ctx, &apps.CollectionRequest{}, &saved)
		body := myApps(saved.Items)
		if err != nil {
			body = `<p>Your apps are unavailable. <a href="/studio?view=apps">Refresh</a></p>`
		}
		app.Respond(w, r, app.Response{Title: "Studio", BodyClass: "studio-page", HTML: tabs("apps") + appActions("apps") + `<div class="page-stack">` + apps.PurchasedHTML(acc.ID) + body + `</div>`})
		return
	case "builds":
		var history apps.BuildsResponse
		err := (apps.Server{}).Builds(ctx, &apps.CollectionRequest{}, &history)
		body := buildHistory(history.Items) + apps.BuildUpdates(r, acc.ID)
		if err != nil {
			body = `<p>Build history is unavailable. <a href="/studio?view=builds">Refresh</a></p>`
		}
		app.Respond(w, r, app.Response{Title: "Studio", BodyClass: "studio-page", HTML: tabs("builds") + appActions("builds") + body})
		return
	}
	body := tabs("create") + appActions("create") + `<div class="page-stack studio-create">
<section class="record-card"><h2>Build an app</h2>` + apps.BuildForm(r, acc) + `</section>
</div>`
	app.Respond(w, r, app.Response{Title: "Studio", BodyClass: "studio-page", HTML: body})
}

func introduction(r *http.Request) string {
	price := "This instance does not charge for builds."
	if quota.Charging() {
		price = "Each AI build costs " + strconv.Itoa(quota.OperationCost(quota.OpAppBuild)) + " credits. Connected services may cost extra."
	}
	title := "Create apps and agents."
	offer := "Publish for free and share a link, or keep the app private."
	if market.Enabled() {
		offer = "Share it for free, sell it for a one-time price or charge credits for individual actions."
	}
	slug, tiles := apps.StudioPreview(r.Context())
	return `<section class="guest-welcome" aria-labelledby="guest-studio-title">
<h1 id="guest-studio-title">` + title + `</h1>
<p>Studio is the composer for your open source AI workspace. Build a web app from a description, create an agent with selected services, or explore scheduled tasks and reusable workflows. Use your creations on Home.</p>
<div class="form-actions"><a class="btn" href="/signup?redirect=%2Fstudio">Get started</a><a href="/pricing">Pricing</a><a href="/studio?view=requests">Request an app</a></div>
</section>
<div class="guest-discover studio-story mb-4">
<section class="record-card"><h2>1. Describe your idea</h2>
<div class="studio-scene studio-prompt"><span>“Make a rhyming game for six-year-olds.”</span><span>“Show three words to choose from.”</span></div>
<p>Start in Studio or <a href="/developers#build-apps">bring an HTML app</a> from ChatGPT, Claude or Codex.</p>
<p class="text-muted">` + price + `</p></section>
<section class="record-card"><h2>2. Try it out</h2>
<div class="studio-scene studio-rhyme" role="group" aria-label="Choose the word that rhymes with cat">
<strong>What rhymes with cat?</strong>
<div><label><input type="radio" name="rhyme" value="2"><span>sun</span></label><label><input type="radio" name="rhyme" value="3"><span>hat</span></label><label><input type="radio" name="rhyme" value="4"><span>dog</span></label></div>
<div aria-live="polite"><span>Choose a word</span><span>Try again</span><span>Yes! Cat and hat rhyme.</span></div></div>
<p>Try a round here. In Studio, test your draft privately and ask for easier words or a new level.</p></section>
<section class="record-card"><h2>3. Publish and share</h2>
<div class="studio-scene studio-poster"><span aria-hidden="true">Aa</span><strong>Rhyme Time</strong><small>Reading · Ages 5–7</small></div>
<p>` + offer + `</p><p>List it in <a href="/apps">Apps</a>. Families can pin it to Home and use the same link after you update it.</p></section>
</div>` + showcaseCard(slug, tiles)
}

func showcaseCard(slug string, items []apps.StudioTile) string {
	link, label := "/apps", "Explore apps"
	if slug != "" {
		link, label = "/apps/"+url.PathEscape(slug), "View Showcase"
	}
	var b strings.Builder
	b.WriteString(`<section class="launcher-section guest-apps" aria-labelledby="studio-examples"><div class="guest-apps-heading"><h2 id="studio-examples">See what others have built</h2><a href="` + html.EscapeString(link) + `">` + label + `</a></div><div class="launcher-grid">`)
	for _, item := range items {
		b.WriteString(`<a class="launcher-tile" href="/apps/` + html.EscapeString(url.PathEscape(item.Slug)) + `"><img src="/apps/` + html.EscapeString(url.PathEscape(item.IconSlug)) + `/icon.svg" alt="" width="44" height="44" loading="lazy"><span>` + html.EscapeString(item.Name) + `</span></a>`)
	}
	b.WriteString(`</div>`)
	if slug != "" {
		b.WriteString(`<p>Enter a free public app in Showcase to reach new people through the weekly leaderboard.</p>`)
	}
	return b.String() + `</section>`
}

func tabs(active string) string {
	switch active {
	case "create", "builds", "sales":
		active = "apps"
	}
	return app.ViewNavigation("Studio views", active, []app.ViewLink{
		{Key: "apps", Label: "Apps", URL: "/studio?view=apps"},
		{Key: "agents", Label: "Agents", URL: "/studio?view=agents"},
		{Key: "workflows", Label: "Workflows", URL: "/studio?view=workflows"},
		{Key: "requests", Label: "Requests", URL: "/studio?view=requests"},
	}, false)
}

// Keep the app lifecycle accessible from every app-management view without
// making build history and sales peer destinations of agents and workflows.
func appActions(active string) string {
	var b strings.Builder
	b.WriteString(`<nav class="form-actions" aria-label="App management">`)
	for _, item := range []app.ViewLink{
		{Key: "create", Label: "New app", URL: "/studio"},
		{Key: "builds", Label: "Builds", URL: "/studio?view=builds"},
		{Key: "sales", Label: "Publish", URL: "/studio?view=sales"},
	} {
		if item.Key == active {
			continue
		}
		b.WriteString(`<a href="` + html.EscapeString(item.URL) + `">` + html.EscapeString(item.Label) + `</a>`)
	}
	return b.String() + `</nav>`
}

func buildHistory(items []apps.BuildStatusResponse) string {
	var b strings.Builder
	b.WriteString(`<section id="builds" class="record-card"><div class="section-card-head"><h2>Builds</h2><a href="/studio?view=builds">Refresh</a></div>`)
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
	b.WriteString(`<section class="record-card" id="my-apps"><h2>Apps</h2>`)
	if len(items) == 0 {
		b.WriteString(`<p><a href="/studio">Create an app</a> or save one from a connected assistant.</p>`)
	}
	for _, item := range items {
		link := "/apps/" + html.EscapeString(url.PathEscape(item.Slug))
		b.WriteString(`<div class="list-row"><div class="grow"><a class="record-title" href="` + link + `">` + html.EscapeString(item.Name) + `</a>` + apps.ListingLabels(item.Visibility, item.Pricing) + `<div class="text-muted text-sm">Updated ` + app.TimeAgo(item.Updated) + `</div></div><div class="form-actions"><a href="` + link + `/edit">Edit</a><a href="` + link + `/versions">Versions</a><a href="` + link + `/share">Publish</a></div></div>`)
	}
	b.WriteString(`</section>`)
	return b.String()
}
