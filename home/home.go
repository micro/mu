// Package home owns public and personal Home views.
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

	"mu/service/events"

	"mu/service/tasks"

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
	view := homeView(r.URL.Query().Get("view"), false).key
	if view == "library" {
		LibraryHandler(w, r)
		return
	}
	if view == "feed" && r.URL.Query().Get("edit") == "1" {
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
	if view == "apps" && r.Method == http.MethodPost {
		appsView(w, r, acc)
		return
	}
	if r.Method != http.MethodGet {
		app.MethodNotAllowed(w, r)
		return
	}
	auth.SetCSRFCookie(w, r)
	if r.URL.Query().Get("view") == "widgets" {
		w.Header().Set("Cache-Control", "private, no-store")
		if r.URL.Query().Get("refresh") == "weather" {
			// Only warm the signed-in account's saved place, after first paint.
			if lat, lon, ok := auth.Located(acc.ID); ok {
				weather.Warm(lat, lon)
			}
			app.RespondJSON(w, map[string]any{"weather": weatherLine(acc.ID)})
			return
		}
		if r.URL.Query().Get("refresh") == "inbox" {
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
	if view == "apps" {
		if app.WantsJSON(r) {
			apps.MyAppsHandler(w, r)
			return
		}
		appsView(w, r, acc)
		return
	}
	if view == "kids" {
		content := KidsHTML(apps.Public(), true)
		if app.WantsJSON(r) {
			app.RespondJSON(w, map[string]any{"html": content, "pending": false})
			return
		}
		app.Respond(w, r, app.Response{Title: "Kids", HTML: app.PageControls("", tabs("kids"), "") + content})
		return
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

func weatherLine(owner string) string {
	lat, lon, located := auth.Located(owner)
	if located {
		if temperature, description, ok := weather.Now(lat, lon); ok {
			return `<a href="/weather">` + html.EscapeString(fmt.Sprintf("%s · %d°C, %s", auth.PlaceName(owner), temperature, description)) + `</a>`
		}
		return `<a href="/weather" data-weather-pending>Weather in ` + html.EscapeString(auth.PlaceName(owner)) + `</a>`
	}
	return ""
}

// Brief contains only the cached world summary; rendering never calls a model.
func shortBrief() string {
	entry, ok := brief.Latest()
	if !ok {
		return ""
	}
	return briefCard("home-brief", entry)
}

func briefCard(id string, entry brief.Entry) string {
	line := strings.TrimSpace(entry.Text)
	if line == "" {
		return ""
	}
	return app.PreviewCard(id, "Brief", "/brief?id="+entry.ID(), `<p class="home-summary">`+html.EscapeString(line)+`</p>`)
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
