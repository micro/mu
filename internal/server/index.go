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
	"mu/service/video"
	"net/http"
	"net/url"
	"strings"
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
	if hostedWorkspace(r) {
		fmt.Fprint(w, app.ConsoleHTML("Micro · Home", publicHubHTML(r.URL.Query().Get("view") == "kids"), nil))
		return
	}
	fmt.Fprint(w, app.ConsoleHTML("Micro", landingHTML(), nil))
}

func publicHubHTML(kids bool) string {
	public := apps.Public()
	if kids {
		return app.PublicHub("Kids", home.KidsHTML(public, false))
	}
	body := home.PublicTiles(public)
	return app.PublicHub("Home", `
<div class="guest-intro-grid">
<div class="page-stack">
<section class="guest-welcome" aria-labelledby="guest-home-title">
<h1 id="guest-home-title">Your personal AI workspace</h1>
<p>Use apps, ask Micro for help and keep up with your inbox, calendar and news. Create and share your own apps and agents in Studio.</p>
<div class="form-actions"><a class="btn" href="/signup">Get started</a><a href="https://github.com/micro/mu">Open source</a></div>
</section>
<section class="guest-feed-intro section-stack gap-2" aria-labelledby="guest-feed-intro-title">
<h2 id="guest-feed-intro-title">Your daily Feed</h2>
<p class="text-secondary">Catch up on <a href="/news">news</a>, <a href="/video">videos</a> and <a href="/markets">market updates</a>. Read Micro’s <a href="/blog">AI-generated blog posts and news digests</a>.</p>
</section>
</div>
<section class="launcher-section guest-assistant" aria-labelledby="guest-assistant-title">
<h2 id="guest-assistant-title">Try Micro without signing up</h2>
<div class="public-demo">
<form action="/" method="post" data-demo-form>
<textarea name="prompt" rows="1" maxlength="1000" aria-label="Ask Micro" aria-describedby="guest-demo-caption" placeholder="Ask Micro a question" required>It’s 9 am and my meeting moved to 11. I need an hour for the report, must send it by 10:30 and have three emails to answer. Plan my morning.</textarea>
<button type="submit">Ask</button>
</form>
<p class="demo-caption" id="guest-demo-caption">Edit this example or ask your own question. This demo can’t see your inbox or calendar.</p>
<p data-demo-status role="status"></p>
<div data-demo-responses aria-live="polite"></div>
</div>
</section>
</div>
<section class="home-story">
<div><h2>Too many places to check?</h2>
<p>Start with a morning brief of upcoming appointments and news you follow. If a meeting moves, check your inbox and calendar on Home, then ask Micro to help you rearrange your morning.</p>
<p>Sign up free to keep your conversations and pin the apps you use. AI and paid tools use <a href="/pricing">credits</a>.</p></div>
<section class="day-example"><h3>One way to plan the morning</h3>
<dl><dt>9:00</dt><dd><strong>Finish the report</strong><br>Keep the first hour free of email.</dd>
<dt>10:00</dt><dd>Review and send the report by 10:30.</dd><dt>10:30</dt><dd>Answer the three emails. Leave five minutes to join the call.</dd><dt>11:00</dt><dd>Project review</dd></dl></section>
</section>
<section class="home-story">
<div><h2>Need a tool for a daily task?</h2>
<p>Open a free app in your browser. Pin it to Home so you can find it again without searching for the link.</p>
<a href="/apps?pricing=free">See all free apps</a></div>
<div class="guest-apps">`+body+`</div>
</section>
<section class="home-story">
<div><h2>Can’t find quite the right app?</h2>
<p>Describe what you need in Studio. Test a private draft, ask for changes and share a link when it’s ready. You can offer your app for free or charge for access.</p>
<a href="/studio">Try the reading game in Studio</a></div>
<blockquote>“Make a reading game for my six-year-old. Give her three words and ask which one rhymes with cat.”</blockquote>
</section>
<section class="landing-section landing-hosting" aria-labelledby="guest-ownership-title">
<h2 id="guest-ownership-title">A space of your own</h2>
<p>Use Micro as a hosted service or <a href="/install">run it yourself</a>. Connect the services you already use, create the tools you need and choose where your workspace lives.</p>
</section>
<section class="home-feed" aria-label="Feed preview">
<details><summary>Preview the Feed</summary>`+guestNewsHTML()+guestDiscoverCards()+`</details></section>
`)
}

func guestDiscoverCards() string {
	var b strings.Builder
	b.WriteString(`<div class="guest-discover" aria-label="Explore">`)
	for _, card := range []struct {
		title, path, content, empty string
	}{
		{"Blog", "/blog", blog.LatestPreview(""), "No posts yet."},
		{"Video", "/video", video.Latest(), "No recent videos."},
		{"Markets", "/markets", markets.HTML(), "Market data is unavailable."},
	} {
		body := card.content
		if body == "" {
			body = "<p>" + card.empty + "</p>"
		}
		b.WriteString(app.PreviewCard("guest-"+strings.ToLower(card.title), card.title, card.path, body))
	}
	b.WriteString(`</div>`)
	return b.String()
}

func guestNewsHTML() string {
	var stories strings.Builder
	for _, headline := range news.HeadlineItems("", 6) {
		link, err := url.Parse(headline.URL)
		if err != nil || link.Hostname() == "" || (link.Scheme != "https" && link.Scheme != "http") {
			continue
		}
		fmt.Fprintf(&stories, `<li><a href="%s">%s</a></li>`, html.EscapeString(link.String()), html.EscapeString(headline.Title))
	}
	items := ""
	if stories.Len() > 0 {
		items = "<ul>" + stories.String() + "</ul>"
	}
	return `<section class="launcher-section guest-news" aria-labelledby="guest-news-title">
<div class="guest-apps-heading"><h2 id="guest-news-title">Latest headlines</h2><a href="/news">All headlines</a></div>
` + items + `
<form action="/news" method="get" class="form-actions">
<input type="search" name="query" aria-label="Search news" placeholder="Search news" maxlength="256" required>
<button type="submit">Search</button>
</form></section>`
}

// landingHTML introduces the workspace before its implementation details.
func landingHTML() string {
	return `<section class="landing-introduction">
<h1 class="landing-headline">Your personal AI workspace.</h1>
<p class="landing-description">Use apps, ask Micro for help and keep up with your inbox and calendar. Create and share your own apps and agents in Studio. Run Mu on your own server.</p>
<div class="form-actions"><a class="btn" href="/signup">Get started</a><a href="/studio">Explore Studio</a></div>
</section>` + landingCanvas() + `
<section class="landing-section" aria-labelledby="landing-preview-title"><h2 id="landing-preview-title">Home in Mu</h2>
<figure class="landing-preview"><img src="/workspace-preview.png" width="1200" height="800" loading="lazy" alt="Mu’s Home Overview showing Ask Micro, apps, recently opened apps, upcoming events and Inbox messages."><figcaption>Home Overview with sample apps, events and messages.</figcaption></figure></section>
<section class="landing-section" aria-labelledby="landing-feed-title"><h2 id="landing-feed-title">Catch up on the news</h2>
<figure class="landing-preview"><img src="/feed-preview.png" width="1440" height="1300" loading="lazy" alt="Mu’s Home Feed with Blog, News, Prayer, Markets, Images and Video cards."><figcaption>Home Feed with sample content. Image credits: NASA and the Library of Congress.</figcaption></figure></section>
<section class="landing-section landing-hosting"><h2>Run it yourself</h2>
<p>Mu is open source. Host your workspace on your own server, with your own domain and data.</p>
<div class="form-actions"><a href="/install">Install Mu</a><a href="/pricing">Pricing</a></div></section>`
}
