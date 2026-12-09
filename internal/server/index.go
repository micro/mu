package server

import (
	"fmt"
	"html"
	"mu/agent"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/origin"
	"mu/service/apps"
	"mu/service/news"
	"net/http"
	"net/url"
	"strconv"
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
		http.Redirect(w, r, "/home", http.StatusSeeOther)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if hostedWorkspace(r) {
		fmt.Fprint(w, app.ConsoleHTML("Home", publicHubHTML(), nil))
		return
	}
	fmt.Fprint(w, app.ConsoleHTML("Micro", landingHTML(), nil))
}

func publicHubHTML() string {
	var tiles strings.Builder
	shown := 0
	for _, record := range apps.Public() {
		if record.Price != 0 {
			continue
		}
		slug := html.EscapeString(url.PathEscape(record.Slug))
		fmt.Fprintf(&tiles, `<a href="/apps/%s" class="launcher-tile"><img src="/apps/%s/icon.svg?v=%s" alt="" width="44" height="44"><span>%s</span></a>`,
			slug, slug, strconv.FormatInt(record.UpdatedAt.Unix(), 10), html.EscapeString(record.Name))
		shown++
		if shown == 10 {
			break
		}
	}
	body := `<p class="text-muted">No public apps are available yet.</p>`
	if shown > 0 {
		body = `<div class="launcher-grid">` + tiles.String() + `</div>`
	}
	return `<div class="public-app-hub">
<section class="guest-welcome" aria-labelledby="guest-home-title">
<h1 id="guest-home-title">Welcome to Mu</h1>
<p>A home for your calendar, inbox and everyday apps, with Micro on hand to help.</p>
<div class="form-actions"><a class="btn" href="/login">Sign in</a><a href="/signup">Create an account</a></div>
</section>
<section class="launcher-section guest-assistant" aria-labelledby="guest-assistant-title">
<h2 id="guest-assistant-title">Ask Micro</h2>
<div class="public-demo">
<form action="/" method="post" data-demo-form>
<textarea name="prompt" rows="1" maxlength="1000" aria-label="Ask Micro" aria-describedby="guest-demo-caption" placeholder="What can I make with eggs and rice?" required></textarea>
<button type="submit">Ask</button>
</form>
<p class="demo-caption" id="guest-demo-caption">Try a quick question. Sign in to keep conversations and use your connected tools.</p>
<p data-demo-status role="status"></p>
<div data-demo-responses aria-live="polite"></div>
</div>
</section>
<div class="guest-home-grid">
<section class="launcher-section guest-apps" aria-labelledby="guest-apps-title">
<div class="guest-apps-heading"><h2 id="guest-apps-title">Try an app</h2><a href="/apps?pricing=free">See all apps</a></div>
<p>Open a free public app without signing in.</p>` + body + `</section>
<div class="guest-home-personal">
` + guestNewsHTML() + `
<section class="launcher-section">
<h2>Upcoming</h2>
<p>Connect Google Calendar from Events to see what’s coming up on Home.</p>
<a href="/login?redirect=%2Fevents">Sign in to open Events</a>
</section>
<section class="launcher-section">
<h2>Inbox</h2>
<p>Read mail and pick up conversations with Micro in one place.</p>
<a href="/login?redirect=%2Finbox">Sign in to open Inbox</a>
</section>
</div></div></div>`
}

func guestNewsHTML() string {
	var stories strings.Builder
	for _, headline := range news.HeadlineItems("", 8) {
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
	return `<section class="launcher-section" aria-labelledby="guest-news-title">
<div class="guest-apps-heading"><h2 id="guest-news-title">News</h2><a href="/news">All headlines</a></div>
` + items + `
<form action="/news" method="get" class="form-actions">
<input type="search" name="query" aria-label="Search news" placeholder="Search news" maxlength="256" required>
<button type="submit">Search</button>
</form></section>`
}

// landingHTML introduces the workspace before its implementation details.
func landingHTML() string {
	return `<section class="landing-introduction">
<h1 class="landing-headline">Your personal workspace.</h1>
<p class="landing-description">Keep your everyday tools together. Read your mail, organise your day, open an app or ask Micro for help.</p>
<div class="form-actions"><a class="btn" href="/signup">Get started</a></div>
</section>` + landingCanvas() + `
<section class="landing-section" aria-labelledby="landing-preview-title"><h2 id="landing-preview-title">Home in Mu</h2>
<figure class="landing-preview"><img src="/workspace-preview.png" width="1200" height="800" loading="lazy" alt="Mu’s Home Overview showing Ask Micro, apps, recently opened apps, upcoming events and Inbox messages."><figcaption>Home Overview with sample apps, events and messages.</figcaption></figure></section>
<section class="landing-section" aria-labelledby="landing-feed-title"><h2 id="landing-feed-title">Catch up on the news</h2>
<figure class="landing-preview"><img src="/feed-preview.png" width="1440" height="1300" loading="lazy" alt="Mu’s Home Feed with Blog, News, Prayer, Markets, Images and Video cards."><figcaption>Home Feed with sample content. Image credits: NASA and the Library of Congress.</figcaption></figure></section>
<section class="landing-section landing-hosting"><h2>Run it yourself</h2>
<p>Mu is open source. Host your workspace on your own server, with your own domain and data.</p>
<div class="form-actions"><a href="/install">Install Mu</a><a href="/pricing">Pricing</a></div></section>`
}
