// Package studio provides the composer for apps, agents and workflows.
package studio

import (
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"mu/agent"
	agentstudio "mu/agent/studio"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/market"
	"mu/internal/quota"
	"mu/internal/service"
	"mu/service/apps"
)

func Handler(w http.ResponseWriter, r *http.Request) {
	// A project type filters Projects. Retain the original view URLs for editors and bookmarks.
	if r.Method == http.MethodGet && !r.URL.Query().Has("view") {
		q := r.URL.Query()
		switch q.Get("type") {
		case "agents", "workflows", "apps":
			r = r.Clone(r.Context())
			q.Set("view", q.Get("type"))
			q.Del("type")
			r.URL.RawQuery = q.Encode()
		}
	}
	if r.URL.Query().Get("view") == "requests" {
		requestsHandler(w, r)
		return
	}
	_, acc, err := auth.RequireSession(r)
	if err != nil {
		if r.Method == http.MethodGet && !r.URL.Query().Has("view") && !r.URL.Query().Has("retry") {
			http.Redirect(w, r, "/?view=studio", http.StatusSeeOther)
			return
		}
		app.RedirectToLogin(w, r)
		return
	}
	if r.Method == http.MethodPost && r.URL.Query().Get("view") == "components" {
		saveComponents(w, r, acc)
		return
	}
	if r.Method == http.MethodPost && r.URL.Query().Get("view") == "release" {
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		if !acc.Admin || r.ParseForm() != nil || !auth.StrictCSRF(r) {
			app.Forbidden(w, r, "Administrator approval required")
			return
		}
		if r.PostForm.Get("decision") != "publish" && r.PostForm.Get("decision") != "draft" {
			app.BadRequest(w, r, "Choose a release action")
			return
		}
		release := apps.PublishFromStudio
		if r.PostForm.Get("decision") == "draft" {
			release = apps.WithdrawFromStudio
		}
		if err := release(acc.ID, r.PostForm.Get("slug"), r.PostForm.Get("version")); err != nil {
			app.Error(w, r, 409, "Release unavailable. Refresh Studio and check the current version and moderation status.")
			return
		}
		if r.PostForm.Get("decision") == "draft" {
			http.Redirect(w, r, "/studio?view=review&slug="+url.QueryEscape(r.PostForm.Get("slug")), 303)
			return
		}
		http.Redirect(w, r, "/studio?view=review", http.StatusSeeOther)
		return
	}
	if r.Method == http.MethodPost && r.URL.Query().Get("view") == "proposal" {
		if !acc.Admin || !agentstudio.Enabled() || acc.ID != agentstudio.Owner() || r.ParseForm() != nil || !auth.StrictCSRF(r) {
			app.Forbidden(w, r, "Administrator approval required")
			return
		}
		action := r.PostForm.Get("decision")
		if (action != "approve" && action != "close") || apps.UpdateProposal(acc.ID, r.PostForm.Get("week"), action) != nil {
			app.Error(w, r, 409, "Refresh Studio to see the current proposal.")
			return
		}
		http.Redirect(w, r, "/studio", http.StatusSeeOther)
		return
	}
	if r.URL.Query().Get("view") == "workflows" {
		workflowPage(w, r, acc)
		return
	}
	if view := r.URL.Query().Get("view"); view == "sales" || view == "payments" {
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
	case "catalogue":
		app.Respond(w, r, app.Response{Title: "Studio", BodyClass: "studio-page", HTML: app.PageControls("", tabs("catalogue"), "") + catalogue()})
		return
	case "review":
		if r.URL.Query().Get("slug") != "" {
			reviewPage(w, r, acc)
			return
		}
		fallthrough
	case "apps", "":
		review := r.URL.Query().Get("view") == "review"
		if !review && r.URL.Query().Has("retry") {
			break
		}
		var saved apps.CollectionResponse
		err := (apps.Server{}).Collection(ctx, &apps.CollectionRequest{}, &saved)
		body := projectList(saved.Items, review)
		if review {
			if err != nil {
				body = "<p>Review queue unavailable.</p>"
			}
			if acc.Admin && agentstudio.Enabled() && acc.ID == agentstudio.Owner() {
				body += pilotStatus(r, acc.ID)
			}
			app.Respond(w, r, app.Response{Title: "Studio", BodyClass: "studio-page", HTML: app.PageControls("", tabs("review"), "") + body})
			return
		}
		if err != nil {
			body = `<p>Projects are unavailable. <a href="/studio">Refresh</a></p>`
		}
		if acc.Admin && agentstudio.Enabled() && acc.ID == agentstudio.Owner() {
			if err == nil {
				launches, credits := 0, 0
				for _, a := range saved.Items {
					launches += a.Launches
					credits += a.Earnings
				}
				body = fmt.Sprintf(`<p>%d launches · %d credits earned · <a href="/studio?view=payments">Sales and payouts</a></p>`, launches, credits) + body
			}

		}
		app.Respond(w, r, app.Response{Title: "Studio", BodyClass: "studio-page", HTML: app.PageControls("", tabs("apps"), appActions("apps")) + `<div class="page-stack">` + body + studioTools() + apps.PurchasedHTML(acc.ID) + `</div>`})
		return

	case "templates":
		app.Respond(w, r, app.Response{Title: "Studio", BodyClass: "studio-page", HTML: app.PageControls("", tabs("templates"), "") + templatesHTML(acc.ID)})
		return
	case "agents":
		if id := r.URL.Query().Get("id"); id != "" && !acc.Admin {
			if a := agent.For(acc.ID, id); a.Ready() {
				editConnections(w, r, acc.ID, a)
				return
			}
		}
		if r.URL.Query().Get("id") != "" || (acc.Admin && r.URL.Query().Get("new") == "1") {
			agent.NewAgentHandler(w, r)
			return
		}
		if r.URL.Query().Get("new") == "1" {
			app.Respond(w, r, app.Response{Title: "New agent", BodyClass: "studio-page", HTML: agentEditor(r)})
			return
		}
		app.Respond(w, r, app.Response{Title: "Studio", BodyClass: "studio-page", HTML: app.PageControls("", tabs("agents"), "") + agentsHTML(acc)})
		return
	case "original":
		apps.Original(w, r, acc.ID)
		return
	case "builds":
		if r.URL.Query().Has("pilot-source") {
			if !acc.Admin {
				http.NotFound(w, r)
				return
			}
			draft, err := apps.StudioCommission()
			if err != nil || draft == nil || draft.State != "review" || (draft.Owner != "" && draft.Owner != acc.ID) {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.Header().Set("Content-Disposition", `attachment; filename="prototype.html.txt"`)
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
			w.Write([]byte(draft.HTML))
			return
		}
		var history apps.BuildsResponse
		err := (apps.Server{}).Builds(ctx, &apps.CollectionRequest{}, &history)
		body := buildHistory(history.Items) + apps.BuildUpdates(r, acc.ID)
		if err != nil {
			body = `<p>Build history is unavailable. <a href="/studio?view=builds">Refresh</a></p>`
		}
		if acc.Admin {
			body = pilotStatus(r, acc.ID) + body
		}
		app.Respond(w, r, app.Response{Title: "Studio", BodyClass: "studio-page", HTML: app.PageControls("", tabs("builds"), appActions("builds")) + body})
		return
	}
	body := app.PageControls("", tabs("create"), appActions("create")) + `<div class="page-stack studio-create">
<section class="record-card"><h2>New project</h2>` + apps.BuildForm(r, acc) + `</section>
</div>`
	app.Respond(w, r, app.Response{Title: "Studio", BodyClass: "studio-page", HTML: body})
}

// PublicPreview renders the interactive example for the public Studio tab.
func PublicPreview(r *http.Request) string {
	price := "This instance does not charge for builds."
	if quota.Charging() {
		price = "Each AI build costs " + strconv.Itoa(quota.OperationCost(quota.OpAppBuild)) + " credits. Connected services may cost extra."
	}

	offer := "Publish for free and share a link, or keep the app private."
	if market.Enabled() {
		offer = "Share it for free, sell it for a one-time price or charge credits for individual actions."
	}
	slug, tiles := apps.StudioPreview(r.Context())
	return `<div class="form-actions mb-4"><a class="btn" href="/signup?redirect=%2Fstudio">Get started</a><a href="/pricing">Pricing</a><a href="/studio?view=requests">Request an app</a></div>
<div class="guest-discover studio-story mb-4">
<section class="record-card"><h2>1. Describe your idea</h2>
<div class="studio-scene studio-prompt"><span>“Make a rhyming game for six-year-olds.”</span><span>“Show three words to choose from.”</span></div>
<p>Describe the app here or <a href="/developers#own-assistant">build with ChatGPT, Claude or Cursor</a> and preview your HTML for free. Test it before sharing.</p>
<p class="text-muted">` + price + `</p></section>
<section class="record-card"><h2>2. Try it out</h2>
<div class="studio-scene studio-rhyme" role="group" aria-label="Choose the word that rhymes with cat">
<strong>What rhymes with cat?</strong>
<div><label><input type="radio" name="rhyme" value="2"><span>sun</span></label><label><input type="radio" name="rhyme" value="3"><span>hat</span></label><label><input type="radio" name="rhyme" value="4"><span>dog</span></label></div>
<div aria-live="polite"><span>Choose a word</span><span>Try again</span><span>Yes! Cat and hat rhyme.</span></div></div>
<p>Try a round here. In Studio, test your draft privately and ask for easier words or a new level.</p></section>
<section class="record-card"><h2>3. Publish and share</h2>
<div class="studio-scene studio-poster"><span aria-hidden="true">Aa</span><strong>Rhyme Time</strong><small>Reading · Ages 5–7</small></div>
<p>` + offer + `</p><p>List it in <a href="/?view=apps">Apps</a>. Families can pin it to Home and use the same link after you update it.</p></section>
</div>` + showcaseCard(slug, tiles)
}

func showcaseCard(slug string, items []apps.StudioTile) string {
	link, label := "/?view=apps", "Explore apps"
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
	if active != "review" && active != "catalogue" {
		active = "projects"
	}
	return app.ViewNavigation("Studio views", active, []app.ViewLink{{Key: "projects", Label: "Projects", URL: "/studio"}, {Key: "review", Label: "Review", URL: "/studio?view=review"}, {Key: "catalogue", Label: "Catalogue", URL: "/studio?view=catalogue"}}, false)
}

func appActions(active string) string {
	if active == "apps" {
		return `<div class="form-actions">` + app.ActionLink("/studio?view=new-app", "New project") + `</div>`
	}
	return ""
}

func studioTools() string {
	return `<details><summary>Studio tools</summary><div class="form-actions">` + app.ActionLinks([]app.ViewLink{{Label: "Agents", URL: "/studio?type=agents"}, {Label: "Workflows", URL: "/studio?type=workflows"}, {Label: "Build history", URL: "/studio?view=builds"}, {Label: "Publishing and sales", URL: "/studio?view=sales"}, {Label: "Requests", URL: "/studio?view=requests"}}) + `</div></details>`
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
		title := buildTitle(item.Prompt)
		link := "/apps/builds/" + html.EscapeString(url.PathEscape(item.ID))
		if item.State == "complete" && strings.HasPrefix(item.URL, "/apps/") {
			link = html.EscapeString(item.URL)
		}
		b.WriteString(`<div class="list-row"><div class="grow"><a class="record-title" href="` + link + `">` + html.EscapeString(string(title)) + `</a><div class="text-muted text-sm">` + state + ` · ` + app.TimeAgo(item.Updated) + `</div></div><a href="` + link + `">` + action + `</a></div>`)
	}
	b.WriteString(`</section>`)
	return b.String()
}

func releaseProjects(items []apps.SavedApp) string { return projectList(items, false) }
func projectList(items []apps.SavedApp, review bool) string {
	var rows strings.Builder
	count := 0
	for _, item := range items {
		if (item.Visibility == "Pending review") != review {
			continue
		}
		count++
		rows.WriteString(projectRow(item))
	}
	if review {
		if count == 0 {
			return `<p>Nothing needs review.</p>`
		}
		return fmt.Sprintf(`<section class="record-card" id="pending"><h2>Pending review (%d)</h2>%s</section>`, count, rows.String())
	}
	if count == 0 {
		return `<p><a href="/studio?view=new-app">Describe a project</a> to build your first app.</p>`
	}
	return `<section class="record-card" id="my-apps"><h2>Projects</h2>` + rows.String() + `</section>`
}
func projectRow(item apps.SavedApp) string {
	label := "View project"
	summary := item.Visibility
	if item.Visibility == "Pending review" {
		label = "Review"
		summary = item.Pricing
	}
	if item.XYZ {
		summary += " · XYZ catalogue"
	}
	if item.Launches > 0 {
		summary += fmt.Sprintf(" · %d launches", item.Launches)
	}
	if item.Earnings > 0 {
		summary += fmt.Sprintf(" · %d credits earned", item.Earnings)
	}
	if len(item.ListingGaps) > 0 && label == "Review" {
		summary += " · Missing " + strings.Join(item.ListingGaps, ", ")
	}
	if !item.Updated.IsZero() {
		summary += " · Updated " + app.TimeAgo(item.Updated)
	}
	return `<div class="reading-row"><a class="grow form-actions" href="/studio?view=review&amp;slug=` + html.EscapeString(url.QueryEscape(item.Slug)) + `"><img width="36" height="36" alt="" src="/apps/` + html.EscapeString(url.PathEscape(item.Slug)) + `/icon.svg?v=` + strconv.FormatInt(item.Updated.Unix(), 10) + `"><span class="grow"><span class="record-title">` + html.EscapeString(item.Name) + `</span><br><span class="text-muted text-sm">` + html.EscapeString(summary) + `</span></span><span>` + label + `</span></a><a class="btn" href="/apps/` + html.EscapeString(url.PathEscape(item.Slug)) + `" target="_blank" rel="noopener">Preview app</a></div>`
}

func pilotStatus(r *http.Request, owner string) string {
	c, err := apps.StudioCommission()
	if err != nil {
		return `<p>Studio pilot status unavailable.</p>`
	}
	if c == nil || c.State == "closed" {
		if !agentstudio.Enabled() {
			return ""
		}
		return `<p>Studio checks for eligible ideas weekly. No proposal is waiting.</p>`
	}
	state, action := "Attempt reserved", ""
	if c.Owner != "" && c.Owner != owner {
		return ""
	}
	form := func(buttons string) string {
		if !agentstudio.Enabled() || owner != agentstudio.Owner() || (c.Owner != "" && c.Owner != owner) {
			return ""
		}
		return `<form method="post" action="/studio?view=proposal">` + app.CSRFField(auth.CSRFToken(r)) + `<input type="hidden" name="week" value="` + html.EscapeString(c.Week) + `">` + buttons + `</form>`
	}
	switch c.State {
	case "pending":
		state = "Awaiting approval"
		action = `<p>One private build and safety review may incur model charges. Nothing will be published.</p>` + form(`<button name="decision" value="approve">Approve build</button> <button name="decision" value="close">Pass</button>`)
	case "approved":
		state = "Approved · waiting for the hourly build check"
		action = form(`<button name="decision" value="close">Cancel build</button>`)
	case "review":
		state = "Ready for review"
		action = `<p>Private draft. Review the source before running it. No app has been installed or published.</p><a href="/studio?view=builds&amp;pilot-source=1">Download source for review</a>`
	case "failed":
		state = "Stopped"
	case "started":
		action = `<p>One build only. An interrupted attempt will not restart automatically.</p>`
	}
	if c.State == "failed" || c.State == "review" {
		action += form(`<button name="decision" value="close">Close and discard draft</button>`)
	}
	return `<section class="record-card"><h2>Studio · ` + state + `</h2><h3>` + html.EscapeString(c.Title) + `</h3><p>` + html.EscapeString(c.Brief) + `</p><p class="text-muted">XYZ roadmap item ` + strconv.Itoa(c.Issue) + ` · Matching public requests: ` + strconv.Itoa(c.Requests) + ` · ` + app.TimeAgo(c.Started) + `</p><p>` + html.EscapeString(c.Detail) + `</p>` + action + `</section>`
}

func buildTitle(prompt string) string {
	title := []rune(strings.Join(strings.Fields(prompt), " "))
	if len(title) > 90 {
		title = append(title[:90], '…')
	}
	if len(title) == 0 {
		title = []rune("App build")
	}
	return string(title)
}

func catalogue() string {
	var b strings.Builder
	b.WriteString(`<section class="record-card"><h2>XYZ catalogue</h2><p>Choose a template to edit its app description before generating. Agents and workflows are listed in the source and are not installed.</p>`)
	for _, template := range []struct{ name, icon, description string }{
		{"Atlas", "🗺️", "Find places and plan journeys"},
		{"Scout", "🔎", "Find jobs and save a shortlist"},
		{"Reel", "🎬", "Curate a video selection"},
		{"Brief", "📰", "Publish a news digest"},
		{"Wave", "🎧", "Programme a listening queue"},
		{"Pulse", "💬", "Browse social posts"},
		{"Circles", "👥", "Organise groups and events"},
		{"Town", "📍", "Explore local news and places"},
	} {
		name := template.name
		slug := strings.ToLower(name)
		b.WriteString(`<div class="reading-row"><span aria-hidden="true">` + template.icon + `</span><div class="grow"><a href="https://github.com/micro/xyz/tree/main/` + slug + `">` + name + ` ↗</a><p class="text-muted text-sm">` + template.description + `</p></div>`)
		b.WriteString(`<a href="/studio?view=new-app&amp;starter=` + slug + `">Use template</a></div>`)
	}
	return b.String() + `<p><a href="/apps/-/catalog">Browse installable apps</a></p></section>`
}
