package server

import (
	"fmt"
	"html"
	"mu/agent"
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
		fmt.Fprint(w, app.ConsoleHTML("Micro · Home", publicHubHTML(r.URL.Query().Get("view") == "kids"), nil))
		return
	}
	fmt.Fprint(w, app.ConsoleHTML("Micro", landingHTML(), nil))
}

func publicHubHTML(kids bool) string {
	var tiles strings.Builder
	shown := 0
	public := apps.Public()
	for _, record := range public {
		// Public visibility alone does not qualify an app for the landing page.
		if record.AuthorID != auth.OperatorID && record.AuthorID != "asim" {
			continue
		}
		if record.Price != 0 || kids && !record.IsKids() {
			continue
		}
		slug := html.EscapeString(url.PathEscape(record.Slug))
		fmt.Fprintf(&tiles, `<a href="/apps/%s" class="launcher-tile"><img src="/apps/%s/icon.svg?v=%s" alt="" width="44" height="44" loading="lazy"><span>%s</span></a>`,
			slug, slug, strconv.FormatInt(record.UpdatedAt.Unix(), 10), html.EscapeString(record.Name))
		shown++
		if shown == 20 {
			break
		}
	}
	body := `<p class="text-muted">No public apps are available yet.</p>`
	if shown > 0 {
		body = `<div class="launcher-grid">` + tiles.String() + `</div>`
	}
	tabs := `<nav class="page-menu" aria-label="Public Home"><a href="/" aria-current="page">Home</a><a href="/?view=kids">Kids</a></nav>`
	if kids {
		return `<div class="public-app-hub"><nav class="page-menu" aria-label="Public Home"><a href="/">Home</a><a href="/?view=kids" aria-current="page">Kids</a></nav>
<section class="guest-welcome" aria-labelledby="guest-kids-title">
<h1 id="guest-kids-title">Play and learn.</h1>
<p>Read a story, practise maths or solve a puzzle together. Pick a free activity to get started.</p>
</section>
<div class="guest-kids-grid">` + guestKidsActivity(public) + `
<section class="launcher-section guest-apps" aria-labelledby="guest-apps-title">
<div class="guest-apps-heading"><h2 id="guest-apps-title">Kids apps</h2><a href="/apps?category=kids&amp;pricing=free">See all Kids apps</a></div>
` + body + `</section></div></div>`
	}
	return `<div class="public-app-hub">` + tabs + `
<div class="guest-intro-grid">
<section class="guest-welcome" aria-labelledby="guest-home-title">
<h1 id="guest-home-title">Your personal space.</h1>
<p>Micro brings your calendar, messages, apps and an assistant together. Try a public app or ask a question here.</p>
<div class="form-actions"><a class="btn" href="/login">Sign in</a><a href="/signup">Create an account</a></div>
</section>
<section class="launcher-section guest-assistant" aria-labelledby="guest-assistant-title">
<h2 id="guest-assistant-title">Ask Micro</h2>
<div class="public-demo">
<form action="/" method="post" data-demo-form>
<textarea name="prompt" rows="1" maxlength="1000" aria-label="Ask Micro" aria-describedby="guest-demo-caption" placeholder="What can I make with eggs and rice?" required></textarea>
<button type="submit">Ask</button>
</form>
<p class="demo-caption" id="guest-demo-caption">Sign in to keep your conversations and use your connected tools.</p>
<p data-demo-status role="status"></p>
<div data-demo-responses aria-live="polite"></div>
</div>
</section>
</div>
<div class="guest-home-grid">
<section class="launcher-section guest-apps" aria-labelledby="guest-apps-title">
<div class="guest-apps-heading"><h2 id="guest-apps-title">Try an app</h2><a href="/apps?pricing=free">All free apps</a></div>
` + body + `</section>
` + guestNewsHTML() + `
</div>
` + guestDiscoverCards() + `
</div>`
}

// Only feature the catalogue publisher's known activities in the Kids page.
func guestKidsActivity(public []*apps.App) string {
	var game, story *apps.App
	for _, record := range public {
		if record.AuthorID != "asim" || record.Price != 0 || !record.IsKids() {
			continue
		}
		switch record.Slug {
		case "pattern-play":
			game = record
		case "story-time-library":
			story = record
		}
	}
	if game == nil && story == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString(`<section class="launcher-section guest-kids-activity" aria-label="Featured activities">`)
	if game != nil {
		b.WriteString(`<div class="guest-apps-heading"><h2>Pattern Play</h2><a href="/apps/pattern-play">Open full app</a></div>` + apps.EmbedHTML("", game.Slug, game.Name))
	}
	if story != nil {
		b.WriteString(`<p><a href="/apps/story-time-library">Read or watch a story</a></p>`)
	}
	b.WriteString(`</section>`)
	return b.String()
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
