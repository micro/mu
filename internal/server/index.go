package server

import (
	"fmt"
	"html"
	"mu/agent"
	"mu/home"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/origin"
	"mu/internal/service"
	"mu/internal/settings"
	"mu/service/apps"
	"mu/service/blog"
	"mu/service/islam"
	"mu/service/maps"
	"mu/service/markets"
	"mu/service/news"
	"mu/service/social"
	"mu/service/video"
	"mu/service/weather"
	"mu/service/web"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

func hostedWorkspace(r *http.Request) bool {
	host := (&url.URL{Host: r.Host}).Hostname()
	if strings.EqualFold(host, "micro.mu") {
		return true
	}
	// The production reverse proxy may forward an internal Host header.
	// The configured public origin remains authoritative for that instance.
	public, err := url.Parse(origin.Self())
	return err == nil && strings.EqualFold(public.Hostname(), "micro.mu") && !origin.IsX402Host(r)
}

// publicDemoEnabled protects a self-hosted operator's model budget. Only the
// configured canonical origin (not an incoming Host header) enables the hosted
// default. An explicit setting overrides either default.
func publicDemoEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(settings.Get("MU_PUBLIC_DEMO"))) {
	case "true", "1", "yes":
		return true
	case "":
		public, err := url.Parse(origin.Self())
		return err == nil && strings.EqualFold(public.Hostname(), "micro.mu")
	default:
		return false
	}
}

// IndexHandler opens a public start page or redirects to the personal workspace.
func IndexHandler(w http.ResponseWriter, r *http.Request) {
	if mucpRootRequest(r) {
		MUCPHandler(w, r)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	if r.Method == http.MethodPost {
		if _, acc := auth.TrySession(r); acc == nil {
			if !publicDemoEnabled() || origin.IsX402Host(r) {
				app.RespondError(w, http.StatusForbidden, "Sign in to ask Micro on this instance.")
				return
			}
			agent.DemoHandler(w, r)
			return
		}
	}
	auth.SetCSRFCookie(w, r)
	if r.Method == http.MethodPost || r.URL.Query().Get("session") != "" || r.URL.Query().Get("continue") != "" || r.URL.Query().Get("agent") != "" {
		agent.ConsoleHandler(w, r)
		return
	}
	if r.Method != http.MethodGet {
		app.MethodNotAllowed(w, r)
		return
	}
	if _, acc := auth.TrySession(r); acc != nil {
		target := "/home"
		if r.URL.Query().Get("view") == "feed" {
			target = "/home?view=feed"
		} else if r.URL.Query().Get("view") == "kids" {
			target = "/apps?view=kids"
		}
		http.Redirect(w, r, target, http.StatusSeeOther)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	hosted := hostedWorkspace(r)
	metadata := publicHomeMetadata(hosted)
	view := r.URL.Query().Get("view")
	title := "Micro · Home"
	if view == "feed" {
		title = "Micro · Feed"
		metadata.Title = title
		if metadata.Canonical != "" {
			metadata.Canonical += "?view=feed"
		}
	}
	fmt.Fprint(w, app.PublicConsoleHTML(title, publicHubHTML(view, publicDemoEnabled() && !origin.IsX402Host(r)), metadata))
}

// publicHomeMetadata describes only the public entry point, never a session
// or the personalised workspace. Use the configured origin, not a forwarded
// host header, when constructing URLs for self-hosted sharing cards.
func publicHomeMetadata(hosted bool) *app.DiscoveryMetadata {
	m := &app.DiscoveryMetadata{
		Title:       "Micro — Your personal AI workspace",
		Description: "Manage your inbox, work with agents and build apps in Studio.",
		SiteName:    "Micro",
		Type:        "website",
	}
	public := origin.Self()
	if hosted {
		public = "https://micro.mu"
	}
	u, err := url.Parse(public)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return m
	}
	base := strings.TrimRight(public, "/")
	m.Canonical = base + "/"
	m.Image = base + "/workspace-preview.png"
	m.ImageAlt = "Micro workspace overview with apps, recent activity, calendar and inbox."
	return m
}

func publicHubHTML(view string, demo bool) string {
	switch view {
	case "kids":
		return app.PublicHub("Kids", home.KidsHTML(apps.Public(), false))
	case "feed":
		return guestFeedHTML(guestNewsHTML(news.GetFeed()), blog.LatestPreview(""), guestVideoHTML(video.LatestVideos(2)), markets.PublicPreview(), social.UpdatesPreview())
	default:
		return guestStartHTML(home.PublicTiles(apps.Public()), demo)
	}
}

func guestStartHTML(tiles string, demo bool) string {
	assistant := `<section class="guest-assistant" aria-label="Ask Micro"><div class="form-actions"><a class="btn" href="/login">Login to ask Micro</a></div></section>`
	if demo {
		assistant = `<section class="guest-assistant" aria-label="Ask Micro">
<div class="public-demo">
<form action="/" method="post" data-demo-form>
<textarea name="prompt" rows="1" maxlength="1000" aria-label="Ask Micro" aria-describedby="guest-demo-caption" placeholder="Ask Micro" required></textarea>
<button type="submit">Ask</button>
</form>
<p class="demo-caption" id="guest-demo-caption">Public chat · Limited replies without tools or personal data.</p>
<p data-demo-status role="status"></p>
<div data-demo-responses aria-live="polite"></div>
</div>
</section>`
	}
	return app.PublicHub("Home", `<div class="guest-start guest-workspace"><div class="guest-tools"><div class="section-card guest-ask">`+assistant+`
<div class="guest-prompts" aria-label="Example requests"><span>Examples</span>
<a href="#sample-day">Plan my day</a><a href="#sample-agent">Compare quotes</a><a href="#sample-app">Build an expense tracker</a></div></div>`+
		app.PreviewCard("guest-apps", "Apps", "/apps?pricing=free", tiles)+guestServicesHTML()+`</div>`+guestExamples+`</div>`)
}

// Examples never use an account, enqueue work or send requests to a model.
const guestExamples = `<section id="guest-examples" aria-labelledby="example-title">
<h2 id="example-title">Example workspace</h2>
<section class="section-card"><h3>Recent</h3>
<details id="sample-day" name="example"><summary>Plan my day <small>Chat</small></summary>
<p><strong>You</strong> What needs my attention today?</p><p><strong>Micro</strong> Choose a printer before your 10:30 launch meeting. Maya needs the final artwork by noon. I’ve compared the two quotes in Work.</p></details>
<details id="sample-app" name="example"><summary>Expense tracker <small>Studio</small></summary>
<p><strong>You</strong> Build a tracker for our £500 launch budget.</p>
<div class="sample-budget"><label>Printing (£)<input type="number" min="0" step="1" value="180" inputmode="numeric"></label><label>Venue (£)<input type="number" min="0" step="1" value="240" inputmode="numeric"></label><output>£80 remaining</output></div></details></section>
<section class="section-card"><h3>Upcoming</h3>
<details name="example"><summary>Launch meeting <small>10:30</small></summary><p>10:30–11:00 with Maya and Sam. Confirm the print order and approve the launch budget.</p></details></section>
<section class="section-card"><h3>Inbox</h3>
<details id="sample-brief" name="example"><summary>Morning brief <small>07:00</small></summary><p><strong>Micro · Every weekday at 07:00</strong></p><p>Review the two print quotes before the 10:30 meeting. You have £260 left after the venue booking.</p><p class="text-muted">Workflow · Check the calendar, inbox and open tasks. Send a short briefing with decisions due today.</p></details>
<details name="example"><summary>Maya · Final artwork <small>09:12</small></summary><p>Can you send the artwork by noon? North Print can deliver on Friday if we confirm today.</p></details></section>
<section class="section-card"><h3>Work</h3>
<details id="sample-agent" name="example"><summary>Compare print quotes <small>Done</small></summary><p><strong>Research agent</strong> For 500 flyers, North Print quoted £180 and City Press quoted £215. Both include Friday delivery. North Print saves £35.</p></details>
<details id="sample-review" name="example"><summary>Reply to Maya <small>Review</small></summary><p><strong>Draft</strong> Let’s use North Print. I’ll send you the artwork by noon so we can confirm Friday delivery.</p><button type="button" data-sample-approve>Approve sample draft</button><p role="status">This example sends no email.</p></details>
<details name="example"><summary>Update launch page <small>In progress</small></summary><p><strong>Studio</strong> Preparing a preview of the website with the new launch date. Publishing requires your approval.</p></details></section></section>`

func guestFeedHTML(headlines, reading, videos, quotes, updates string) string {
	left := headlines + guestFeedCard("social", "Social", "/social", updates) + guestFeedCard("blog", "Blog", "/blog", reading)
	right := guestFeedCard("markets", "Markets", "/markets", quotes) + guestFeedCard("video", "Video", "/video", videos)
	content := `<div class="page-stack">` + left + right + `</div>`
	if right != "" {
		content = `<div class="dashboard-columns"><div class="page-stack">` + left +
			`</div><div class="page-stack">` + right + `</div></div>`
	}
	if left == "" && right == "" {
		content = `<p class="text-muted">No public updates yet. <a href="/services">Explore services</a></p>`
	}
	return app.PublicHub("Feed", `<div class="page-stack guest-start">`+content+`</div>`)
}

// guestServicesHTML links to public information pages using their service
// specs and the existing shortcut styling. Paid actions on those pages keep
// their own gates; we do not preview account-only services on guest Home.
func guestServicesHTML() string {
	specs := []service.Spec{news.Spec, video.Spec, web.Spec, markets.Spec, social.Spec, islam.Spec, maps.Spec}
	// There is no guest forecast to show on arrival and a metered forecast
	// requires an account. Only offer Weather as a shortcut when the existing
	// location picker can actually return a forecast for a signed-out visitor.
	if weather.GuestForecastAllowed() {
		specs = append(specs, weather.Spec)
	} else {
		specs = append(specs, blog.Spec)
	}
	sort.SliceStable(specs, func(i, j int) bool {
		return strings.ToLower(specs[i].NavLabel()) < strings.ToLower(specs[j].NavLabel())
	})
	var b strings.Builder
	b.WriteString(`<nav class="service-shortcuts" aria-label="Public services">`)
	for _, spec := range specs {
		b.WriteString(`<a href="` + html.EscapeString(spec.Page) + `">` + app.ServiceIcon(spec) + `<span>` + html.EscapeString(spec.NavLabel()) + `</span></a>`)
	}
	b.WriteString(`</nav>`)
	return app.PreviewCard("guest-services", "Services", "/services", b.String())
}

// Public Home is a start page over the existing public data. Omit cards whose
// caches are empty rather than advertising an empty feed or fetching on GET.
func guestFeedCard(key, title, path, body string) string {
	if strings.TrimSpace(body) == "" {
		return ""
	}
	return app.PreviewCard("guest-"+key, title, path, body)
}

func guestNewsHTML(posts []*news.Post) string {
	var stories strings.Builder
	count := 0
	for _, headline := range news.PreviewPosts(posts, time.Now(), 4) {
		if headline == nil || strings.TrimSpace(headline.Title) == "" {
			continue
		}
		link, err := url.Parse(headline.URL)
		if err != nil || link.Hostname() == "" || (link.Scheme != "https" && link.Scheme != "http") {
			continue
		}
		href := link.String()
		if headline.ID != "" {
			href = "/news?id=" + url.QueryEscape(headline.ID)
		}
		metadata := link.Hostname()
		if !headline.PostedAt.IsZero() {
			metadata += " · " + app.TimeAgo(headline.PostedAt)
		}
		fmt.Fprintf(&stories, `<a class="collection-item" href="%s"><span class="collection-title">%s</span><span class="collection-preview">%s</span></a>`, html.EscapeString(href), html.EscapeString(headline.Title), html.EscapeString(metadata))
		count++
		if count == 4 {
			break
		}
	}
	items := stories.String()
	if count == 0 {
		items = `<p class="text-muted">No headlines available yet.</p>`
	} else {
		items = `<div class="collection-list">` + items + `</div>`
	}
	return app.PreviewCard("guest-news", "News", "/news", items)
}

func guestVideoHTML(videos []*video.Result) string {
	var b strings.Builder
	for _, v := range videos {
		if v == nil || strings.TrimSpace(v.Title) == "" {
			continue
		}
		// ThumbURL validates the ID and uses the same local proxy as the Video
		// page. Do not trust provider-rendered HTML or third-party URLs here.
		thumb := video.ThumbURL(v.ID)
		if thumb == "" {
			continue
		}
		href := "/video?id=" + url.QueryEscape(v.ID)
		fmt.Fprintf(&b, `<article class="thumbnail"><a href="%s"><img src="%s" loading="lazy" alt=""><h3>%s</h3></a><div class="metadata-row">%s</div></article>`, html.EscapeString(href), html.EscapeString(thumb), html.EscapeString(v.Title), html.EscapeString(v.Channel))
	}
	return b.String()
}
