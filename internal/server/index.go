package server

import (
	"fmt"
	"html"
	"mu/agent"
	"mu/home"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/origin"
	"mu/service/apps"
	"mu/service/blog"
	"mu/service/markets"
	"mu/service/news"
	"mu/service/social"
	"mu/service/video"
	"net/http"
	"net/url"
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

// IndexHandler opens the workspace or its public app hub on the hosted service.
// Self-hosted instances retain their landing page and legacy conversation URLs.
func IndexHandler(w http.ResponseWriter, r *http.Request) {
	if mucpRootRequest(r) {
		MUCPHandler(w, r)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	if r.Method == http.MethodPost {
		if _, acc := auth.TrySession(r); acc == nil {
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
		if r.URL.Query().Get("view") == "kids" {
			target += "?view=kids"
		}
		http.Redirect(w, r, target, http.StatusSeeOther)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	hosted := hostedWorkspace(r)
	metadata := publicHomeMetadata(hosted)
	if hosted {
		fmt.Fprint(w, app.PublicConsoleHTML("Micro · Home", publicHubHTML(r.URL.Query().Get("view") == "kids"), metadata))
		return
	}
	fmt.Fprint(w, app.PublicConsoleHTML("Micro", landingHTML(), metadata))
}

// publicHomeMetadata describes only the public entry point, never a session
// or the personalised workspace. Use the configured origin, not a forwarded
// host header, when constructing URLs for self-hosted sharing cards.
func publicHomeMetadata(hosted bool) *app.DiscoveryMetadata {
	m := &app.DiscoveryMetadata{
		Title:       "Micro — Your personal AI workspace",
		Description: "Ask Micro, keep up with your day, and use apps, agents and services in an independent personal AI workspace.",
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

func publicHubHTML(kids bool) string {
	public := apps.Public()
	if kids {
		return app.PublicHub("Kids", home.KidsHTML(public, false))
	}
	return guestStartHTML(home.PublicTiles(public), guestNewsHTML(news.GetFeed()), blog.LatestPreview(""), guestVideoHTML(video.LatestVideos(2)), markets.PublicPreview(), social.UpdatesPreview())
}

func guestStartHTML(tiles, headlines, reading, videos, quotes, updates string) string {
	return app.PublicHub("Home", `<div class="page-stack guest-start">
<div class="guest-apps-heading"><h1 id="guest-home-title">Home</h1><a class="btn" href="/signup">Get started</a></div>
<section class="guest-assistant" aria-label="Ask Micro">
<div class="public-demo">
<form action="/" method="post" data-demo-form>
<textarea name="prompt" rows="1" maxlength="1000" aria-label="Ask Micro" aria-describedby="guest-demo-caption" placeholder="Ask Micro a question" required></textarea>
<button type="submit">Ask</button>
</form>
<p class="demo-caption" id="guest-demo-caption">Try Micro without an account.</p>
<p data-demo-status role="status"></p>
<div data-demo-responses aria-live="polite"></div>
</div>
</section>
<div class="guest-home-grid">
<div class="page-stack">`+headlines+guestFeedCard("social", "Social", "/social", updates)+guestFeedCard("blog", "Blog", "/blog", reading)+`</div>
<div class="page-stack">
<section class="launcher-section guest-apps section-stack" aria-labelledby="guest-apps-title">
<div class="guest-apps-heading"><h2 id="guest-apps-title">Apps</h2><a href="/apps?pricing=free">See all free apps</a></div>
`+tiles+`
</section>`+guestFeedCard("video", "Video", "/video", videos)+
		guestFeedCard("markets", "Markets", "/markets", quotes)+`</div>
</div>
<div class="form-actions"><a href="https://github.com/micro/mu">Open source</a><a href="/install">Install Micro</a><a href="/pricing">Pricing</a><a href="/services">Services</a></div>
</div>`)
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
	return `<section class="launcher-section guest-news section-stack" aria-labelledby="guest-news-title">
<div class="guest-apps-heading"><h2 id="guest-news-title">News</h2><a href="/news">All headlines</a></div>
` + items + `
</section>`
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

// landingHTML introduces the workspace before its implementation details.
func landingHTML() string {
	return `<section class="landing-introduction">
<h1 class="landing-headline">Your personal AI workspace.</h1>
<p class="landing-description">Use apps, ask Micro for help and keep up with your inbox and calendar. Create and share your own apps and agents in Studio. Run Micro on your own server.</p>
<div class="form-actions"><a class="btn" href="/signup">Get started</a><a href="/studio">Explore Studio</a></div>
</section>` + landingCanvas() + `
<section class="landing-section" aria-labelledby="landing-preview-title"><h2 id="landing-preview-title">Home in Micro</h2>
<figure class="landing-preview"><img src="/workspace-preview.png" width="1200" height="800" loading="lazy" alt="Micro’s Home Overview showing Ask Micro, apps, recently opened apps, upcoming events and Inbox messages."><figcaption>Home Overview with sample apps, events and messages.</figcaption></figure></section>
<section class="landing-section" aria-labelledby="landing-feed-title"><h2 id="landing-feed-title">Catch up on the news</h2>
<figure class="landing-preview"><img src="/feed-preview.png" width="1440" height="1300" loading="lazy" alt="Micro’s Home Feed with Blog, News, Prayer, Markets, Images and Video cards."><figcaption>Home Feed with sample content. Image credits: NASA and the Library of Congress.</figcaption></figure></section>
<section class="landing-section landing-hosting"><h2>Run it yourself</h2>
<p>Micro is open source. Host your workspace on your own server, with your own domain and data.</p>
<div class="form-actions"><a href="/install">Install Micro</a><a href="/pricing">Pricing</a></div></section>`
}
