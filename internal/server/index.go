package server

import (
	"fmt"
	"mu/agent"
	"mu/internal/app"
	"mu/internal/auth"
	"net/http"
	"net/url"
	"strings"
)

func hostedWorkspace(r *http.Request) bool {
	host := (&url.URL{Host: r.Host}).Hostname()
	return strings.EqualFold(host, "micro.mu")
}

// IndexHandler opens the workspace or its sign-in page on the hosted service.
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
		fmt.Fprint(w, app.ConsoleHTML("Workspace", hostedEntryHTML(), nil))
		return
	}
	fmt.Fprint(w, app.ConsoleHTML("Micro", landingHTML(), nil))
}

func hostedEntryHTML() string {
	return `<section class="workspace-entry" aria-label="Open Mu">
<h1>Open your workspace</h1>
<div class="workspace-entry-choices">
<a href="/login"><span class="workspace-entry-icon"><img src="/account.png" alt="" width="40" height="40"></span><strong>Sign in</strong><span>Your mail, apps and plans</span></a>
<a href="/apps?pricing=free"><span class="workspace-entry-icon"><img src="/apps.svg" alt="" width="40" height="40"></span><strong>Try public apps</strong><span>Browse free apps</span></a>
</div>
</section>`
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
