package home

import (
	"fmt"
	"html"
	"mu/agent"
	"mu/agent/brief"
	"mu/studio"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/origin"
	"mu/internal/service"
	"mu/internal/settings"
	"mu/service/apps"
	"mu/service/blog"
	"mu/service/images"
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

// PublicHandler serves the public views of Home and resumes signed-in sessions.
func PublicHandler(w http.ResponseWriter, r *http.Request, hosted bool) {
	w.Header().Set("Cache-Control", "private, no-store")
	q := r.URL.Query()
	if !origin.PublicHome() {
		if _, acc := auth.TrySession(r); acc == nil {
			if r.Method != http.MethodGet {
				app.RespondError(w, http.StatusForbidden, "Sign in to use Micro.")
				return
			}
			login := "/login"
			if r.URL.RawQuery != "" {
				login += "?redirect=" + url.QueryEscape("/?"+r.URL.RawQuery)
			}
			http.Redirect(w, r, login, http.StatusSeeOther)
			return
		}
	}
	conversation := q.Get("session") != "" || q.Get("continue") != "" || q.Get("agent") != ""
	if !conversation && q.Get("view") == "apps" && (r.Method == http.MethodGet || r.Method == http.MethodPost) {
		_, acc := auth.TrySession(r)
		if acc != nil && r.Method == http.MethodGet {
			http.Redirect(w, r, discoveryURL(true, r.URL.Query().Get("pricing")), http.StatusSeeOther)
			return
		}
		appsView(w, r, acc)
		return
	}
	if r.Method == http.MethodPost {
		if _, acc := auth.TrySession(r); acc == nil {
			if !publicDemoEnabled() || origin.IsX402Host(r) {
				app.RespondError(w, http.StatusForbidden, "Sign in to ask Micro on this instance.")
				return
			}
			agent.PublicChat(w, r, guestContext)
			return
		}
	}
	auth.SetCSRFCookie(w, r)
	if r.Method == http.MethodPost || conversation {
		agent.ConsoleHandler(w, r)
		return
	}
	if r.Method != http.MethodGet {
		app.MethodNotAllowed(w, r)
		return
	}
	tab := homeView(q.Get("view"), true)
	view, target := tab.key, tab.personal
	if view == "studio" {
		target = "/studio"
	}
	if _, acc := auth.TrySession(r); acc != nil {
		http.Redirect(w, r, target, http.StatusSeeOther)
		return
	}
	if view == "overview" {
		// The default login destination needs no return parameter.
		target = ""
	}
	if r.URL.Query().Get("view") == "live" {
		snap := publicHomeSnapshot("")
		app.RespondJSON(w, map[string]string{"cards": snap.cards(), "recent": snap.recent(), "edition": snap.Edition.ID()})
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")

	metadata := publicHomeMetadata(hosted)

	title := "Micro · Home"
	if view != "overview" {
		title = "Micro · " + tab.label
		metadata.Title = title
		if metadata.Canonical != "" {
			metadata.Canonical += "?view=" + view
		}
	}
	fmt.Fprint(w, app.PublicConsoleHTML(title, publicHubHTML(r, view, publicDemoEnabled() && !origin.IsX402Host(r), hosted), metadata, target))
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

func publicHubHTML(r *http.Request, view string, demo, hosted bool) string {
	switch view {
	case "studio":
		return publicView("studio", studio.PublicPreview(r))
	case "kids":
		return publicView("kids", KidsHTML(apps.Public(), false))
	case "feed":
		return PublicFeedHTML(news.GetFeed(), blog.LatestPreview(""), guestVideoHTML(video.LatestVideos(2)), markets.PublicPreview(), social.UpdatesPreview())
	default:
		if !strings.EqualFold(strings.TrimSpace(settings.Get("MU_PUBLIC_HOME")), "full") {
			edition, _ := brief.PublicEdition("")
			image := ""
			if src, theme, ok := images.Today(); ok && strings.HasPrefix(src, "/images/daily/") {
				image = `<a class="start-image" href="/images" aria-label="Image of the day"><img src="` + html.EscapeString(src) + `?size=thumb" alt="` + html.EscapeString(theme) + `"></a>`
			}
			return publicView("overview", `<div class="page-stack guest-start public-start">`+image+`<div class="section-card guest-ask">`+guestAssistant(demo, edition)+`</div>`+briefCard("guest-today", edition)+`</div>`)
		}
		public := apps.Public()
		return guestStartHTML(PublicTiles(public), demo, studioShowcase(public, hosted))
	}
}

func guestAssistant(demo bool, edition brief.Entry) string {
	assistant := `<section class="guest-assistant" aria-label="Ask Micro"><div class="form-actions"><a class="btn" href="/login">Login to ask Micro</a></div></section>`
	if demo {
		assistant = `<section class="guest-assistant" aria-label="Ask Micro">
<div class="public-demo">
<div data-demo-responses role="log" aria-live="polite"></div>
<form class="composer" action="/" method="post" data-demo-form data-edition="` + edition.ID() + `">
<textarea name="prompt" rows="1" maxlength="1000" aria-label="Ask Micro" aria-describedby="guest-demo-caption" placeholder="Ask Micro" required></textarea>
<button type="submit">Ask</button>
</form>
<p class="demo-caption" id="guest-demo-caption">Ask about the public briefing and updates. No access to private data.</p>
<p data-demo-status role="status"></p>
</div>
</section>`
	}
	return assistant
}

func guestStartHTML(tiles string, demo bool, showcase string) string {
	snap := publicHomeSnapshot("")
	assistant := guestAssistant(demo, snap.Edition)
	return publicView("overview", `<div class="guest-start guest-workspace"><div class="guest-tools"><div class="section-card guest-ask"><p class="home-summary" data-public-greeting>Hello, how can I help?</p>`+assistant+`</div>`+
		showcase+snap.recent()+app.PreviewCard("guest-apps", "Apps", "/apps", tiles)+guestServicesHTML()+`</div>`+snap.cards()+`</div>`)
}

// PublicFeedHTML renders the public feed from public previews only.
func PublicFeedHTML(posts []*news.Post, reading, videos, quotes, updates string) string {
	headlines := guestNewsHTML(posts)
	edition, _ := brief.PublicEdition("")
	left := briefCard("guest-today", edition) +
		guestFeedCard("blog", "Blog", "/blog", reading) +
		headlines + guestFeedCard("social", "Social", "/social", updates)
	right := guestFeedCard("markets", "Markets", "/markets", quotes) + guestFeedCard("video", "Video", "/video", videos)
	content := feedColumns(left, right)
	if left == "" && right == "" {
		content = `<p class="text-muted">No public updates yet. <a href="/services">Explore services</a></p>`
	}
	return publicView("feed", `<div class="page-stack guest-start">`+content+`</div>`)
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
