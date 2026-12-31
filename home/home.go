// Package home owns the authenticated personal overview and saved collections.
package home

import (
	"fmt"
	"html"
	"mu/internal/service"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"

	"mu/account"
	"mu/agent"
	"mu/agent/brief"
	"mu/inbox"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/quota"
	"mu/internal/thread"
	"mu/service/apps"
	"mu/service/blog"
	"mu/service/events"
	"mu/service/markets"
	"mu/service/news"
	"mu/service/social"
	"mu/service/tasks"
	"mu/service/video"
	"mu/service/weather"
	"mu/work"
	"time"
)

func Handler(w http.ResponseWriter, r *http.Request) {
	_, acc, err := auth.RequireSession(r)
	if err != nil {
		app.RedirectToLogin(w, r)
		return
	}
	if r.URL.Query().Get("session") != "" || r.URL.Query().Get("continue") != "" {
		agent.ConsoleHandler(w, r)
		return
	}
	if r.URL.Query().Get("view") == "library" {
		LibraryHandler(w, r)
		return
	}
	if r.URL.Query().Get("view") == "feed" && r.URL.Query().Get("edit") == "1" {
		w.Header().Set("Cache-Control", "private, no-store")
		switch r.Method {
		case http.MethodGet:
			auth.SetCSRFCookie(w, r)
			app.Respond(w, r, app.Response{Title: "Edit feed", HTML: feedSettingsPage(r, acc.ID)})
		case http.MethodPost:
			saveFeedSettings(w, r, acc.ID)
		default:
			app.MethodNotAllowed(w, r)
		}
		return
	}
	if r.Method != http.MethodGet {
		app.MethodNotAllowed(w, r)
		return
	}
	auth.SetCSRFCookie(w, r)
	if r.URL.Query().Get("view") == "widgets" {
		if r.URL.Query().Get("refresh") == "inbox" {
			w.Header().Set("Cache-Control", "private, no-store")
			line, question := personalUpdate(acc, account.LocalNow(acc.ID))
			app.RespondJSON(w, map[string]any{"html": homeWidgets(acc.ID), "line": line, "question": question})
			return
		}
		events.Overview(acc.ID, events.PreviewLimit)
		app.RespondJSON(w, map[string]any{"html": homeWidgets(acc.ID)})
		return
	}

	if r.URL.Query().Get("view") == "activity" {
		activityPage(w, r, acc)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	if r.URL.Query().Get("view") == "apps" {
		if app.WantsJSON(r) {
			apps.MyAppsHandler(w, r)
			return
		}
		app.Respond(w, r, app.Response{Title: "Home", HTML: app.PageControls("", tabs("apps"), "") + personalApps(acc.ID)})
		return
	}
	if r.URL.Query().Get("view") == "kids" {
		content := KidsHTML(apps.Public(), true)
		if app.WantsJSON(r) {
			app.RespondJSON(w, map[string]any{"html": content, "pending": false})
			return
		}
		app.Respond(w, r, app.Response{Title: "Kids", HTML: app.PageControls("", app.AppViews("kids"), "") + content})
		return
	}
	view := "overview"
	if r.URL.Query().Get("view") == "feed" {
		view = "feed"
	}

	if view == "overview" && r.URL.Query().Get("view") != "overview" && !app.WantsJSON(r) {
		if ask := r.URL.Query().Get("ask"); ask != "" {
			conversation := agent.HomeConversation(acc.ID, ask)
			if conversation == nil {
				app.NotFound(w, r, "Conversation not found")
				return
			}
			http.Redirect(w, r, agent.Path(acc.ID, "")+"?session="+url.QueryEscape(conversation.ID), http.StatusSeeOther)
			return
		}
		now := account.LocalNow(acc.ID)
		header := `<div class="home-date"><time datetime="` + now.Format("2006-01-02") + `">` + now.Format("Monday, 2 January") + `</time><span id="home-weather">` + weatherLine(acc.ID) + `</span></div>`
		app.Respond(w, r, app.Response{Title: "Home", HTML: app.PageControls("", tabs("overview"), header) + workspace(acc.ID, presence(acc, now)+agent.HomeComposer(acc.ID)+`<span class="home-links">`+todayBrief(acc.ID, now)+`<a href="/search">Search workspace</a><a href="/inbox?view=chats">All chats</a></span>`)})
		return
	}
	snapshot, pending := overview(acc)
	content := overviewHTML(acc)
	source := "/home?view=overview"
	if view == "feed" {
		content = feedHTML(snapshot, acc.ID)
		source = "/home?view=feed"
		// Feed snapshots are already in the response. Only a background card
		// warrants replacing the feed after paint.
		pending = pending && slices.ContainsFunc(feedServices(), func(spec service.Spec) bool {
			return spec.Card.Set() && !spec.Card.IsCached()
		})
	}
	// Refresh only the selected view; never replace the prompt or a draft.
	if r.URL.Query().Get("view") == "overview" || app.WantsJSON(r) {
		app.RespondJSON(w, map[string]any{"html": content, "pending": pending, "weather": weatherLine(acc.ID)})
		return
	}
	now := account.LocalNow(acc.ID)
	header := `<div data-home-overview class="home-date"><time datetime="` + now.Format("2006-01-02") + `">` + now.Format("Monday, 2 January") + `</time><span id="home-weather">` + weatherLine(acc.ID) + `</span></div>`
	controls := header
	if view == "feed" {
		controls += `<div class="form-actions">` + app.ActionLink(feedURL+"&edit=1", "Edit feed") + `</div>`
	}
	body := `<div class="section-body">` + app.PageControls("", tabs(view), controls)
	if view == "overview" {
		if quota.Charging() && !acc.Admin && !acc.Agent && quota.Available(acc.ID) < quota.OperationCost(quota.OpAgentRun) {
			body += `<section class="record-card"><h2>Activate your assistant</h2><p>Choose a monthly plan or add prepaid credits for personal chat and tools.</p><div class="form-actions"><a class="btn" href="/pricing">Choose a plan</a><a href="/account/topup">Add credit</a></div></section>`
		} else {
			body += workspace(acc.ID, presence(acc, now)+agent.HomeComposer(acc.ID))
		}
	}
	body += `</div><div data-home-overview id="home-overview-content" data-source="` + html.EscapeString(source) + `" data-pending="` + fmt.Sprint(pending) + `">` + content + `</div>`
	app.Respond(w, r, app.Response{Title: "Home", HTML: `<div class="page-stack">` + body + `</div>`})
}

func tabs(active string) string { return app.HomeViews(active) }

func weatherLine(owner string) string {
	lat, lon, located := auth.Located(owner)
	if located {
		if temperature, description, ok := weather.Now(lat, lon); ok {
			return `<a href="/weather">` + html.EscapeString(fmt.Sprintf("%s · %d°C, %s", auth.PlaceName(owner), temperature, description)) + `</a>`
		}
		return `<a href="/weather">Weather in ` + html.EscapeString(auth.PlaceName(owner)) + `</a>`
	}
	return ""
}

// Brief contains only the cached world summary; rendering never calls a model.
func shortBrief() string {
	entry, ok := brief.Latest()
	line := entry.Text
	if !ok {
		return ""
	}
	return app.PreviewCard("home-brief", "Brief", "/brief?id="+entry.ID(), `<p class="home-summary">`+html.EscapeString(line)+`</p>`)
}

func overviewHTML(acc *auth.Account) string {
	var left, right strings.Builder
	left.WriteString(agentsCard(acc.ID))
	if preview := inbox.Preview(acc.ID); preview != "" {
		left.WriteString(app.PreviewCard("home-inbox", "Inbox", "/inbox", preview))
	}
	right.WriteString(events.Preview(acc.ID, events.CachedOverview(acc.ID)))
	right.WriteString(work.ScheduledCard(acc.ID))
	columns := `<div class="dashboard-columns"><div class="page-stack">` + left.String() + `</div><div class="page-stack">` + right.String() + `</div></div>`
	if left.Len() == 0 {
		columns = `<div class="page-col">` + right.String() + `</div>`
	}
	return `<div class="page-stack">` + pinnedServices(acc) + columns + `</div>`
}

func feedHTML(snapshot overviewSnapshot, owner string) string {
	var left, right strings.Builder
	prefs := auth.FeedSettings(owner)
	if !slices.Contains(prefs.Hidden, "brief") {
		left.WriteString(shortBrief())
	}
	if !slices.Contains(prefs.Hidden, "blog") {
		reading := blog.LatestPreview(owner)
		if reading == "" {
			reading = `<p class="text-muted">Published articles will appear here.</p>`
		}
		left.WriteString(app.PreviewCard("home-blog", "Blog", "/blog", `<div class="home-card-content">`+reading+`</div>`))
	}
	if !slices.Contains(prefs.Hidden, "social") {
		if _, ok := service.SpecFor("social"); ok {
			updates := social.UpdatesPreview()
			if updates == "" {
				updates = `<p class="text-muted">No updates yet.</p>`
			}
			left.WriteString(app.PreviewCard("home-social", "Social", "/social", updates+app.SectionLink("Post an update", "/social#social-form")))
		}
	}

	for _, spec := range feedServices() {
		if slices.Contains(prefs.Hidden, spec.Name) {
			continue
		}
		column := &left
		if spec.Name == "video" || spec.Name == "images" || spec.Name == "prayer" || spec.Name == "markets" {
			column = &right
		}
		body := snapshot.cards[spec.Name]
		switch {
		case spec.Name == "news" && len(prefs.News) != 0:
			body = news.PersonalHeadlines(prefs.News)
		case spec.Name == "video" && len(prefs.Video) != 0:
			body = video.PersonalVideos(prefs.Video)
		case spec.Name == "markets" && len(prefs.Markets) != 0:
			body = markets.PersonalPrices(prefs.Markets)
		case spec.Card.IsCached():
			body = spec.Card.Render(service.For(owner)).HTML
		}
		if body == "" {
			body = `<p class="text-muted">` + html.EscapeString(spec.Description) + `</p>`
		}
		column.WriteString(app.PreviewCard("home-service-"+spec.Name, spec.NavLabel(), spec.Page, `<div class="home-card-content">`+body+`</div>`))
	}
	if left.Len() == 0 && right.Len() == 0 {
		return `<p class="text-muted">No cards to show. <a href="` + editFeedURL + `">Edit feed</a> to add them back.</p>`
	}
	if left.Len() == 0 || right.Len() == 0 {
		return `<div class="page-stack">` + left.String() + right.String() + `</div>`
	}
	return `<div class="page-stack">` + feedColumns(left.String(), right.String()) + `</div>`
}
func feedColumns(left, right string) string {
	if left == "" || right == "" {
		return `<div class="page-stack">` + left + right + `</div>`
	}
	return `<div class="dashboard-columns feed-columns"><div class="page-stack">` + left + `</div><div class="page-stack">` + right + `</div></div>`
}

func agentsCard(owner string) string {
	var b strings.Builder
	b.WriteString(`<div class="collection-list">`)
	for i, a := range agent.ClientAgents(owner) {
		if i == 4 {
			break
		}
		fmt.Fprintf(&b, `<a class="collection-item" href="%s"><span class="collection-title">%s</span><span class="collection-preview">%s</span></a>`, html.EscapeString(agent.Path(owner, a.ID)), html.EscapeString(a.Name), html.EscapeString(a.Description))
	}
	b.WriteString(`</div>`)
	return app.PreviewCard("home-agents", "Agents", "/agents", b.String())
}

func pinnedServices(acc *auth.Account) string {
	services := service.Pinned(acc.PinnedServices())
	sort.SliceStable(services, func(i, j int) bool {
		return strings.ToLower(services[i].NavLabel()) < strings.ToLower(services[j].NavLabel())
	})
	var b strings.Builder
	for _, spec := range services {
		b.WriteString(`<a href="` + html.EscapeString(spec.Page) + `">` + app.ServiceIcon(spec) + `<span>` + html.EscapeString(spec.NavLabel()) + `</span></a>`)
	}
	if b.Len() == 0 {
		return ""
	}
	return app.PreviewCard("home-services", "Services", "/services", `<nav class="service-shortcuts" aria-label="Services">`+b.String()+`</nav>`)
}

// Link to the delivered message without copying private mail into Home.
func todayBrief(owner string, now time.Time) string {
	schedule := agent.Brief(owner)
	if schedule == nil {
		return ""
	}
	for _, t := range tasks.LatestOccurrences(owner) {
		if t.Occurrence.Schedule != schedule.ID || t.Occurrence.MessageID == "" || t.Status != tasks.StatusDone || t.Due.In(now.Location()).Format(time.DateOnly) != now.Format(time.DateOnly) {
			continue
		}
		if th := thread.ByRef(owner, t.Occurrence.MessageID); th != nil {
			return app.TextLink("Morning brief", "/inbox?id="+url.QueryEscape(th.ID))
		}
	}
	return ""
}
