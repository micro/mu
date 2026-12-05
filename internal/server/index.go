package server

import (
	"fmt"
	"mu/agent"
	"mu/internal/app"
	"mu/internal/auth"
	"net/http"
)

// IndexHandler owns the public front door. Legacy conversation URLs remain
// usable, but signed-in visits without a conversation go to Home.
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
	fmt.Fprint(w, app.ConsoleHTML("Micro", landingHTML(), nil))
}

// The public front door lets people try an app before creating an account.
func landingHTML() string {
	return `<section class="landing-introduction">
<h1>Micro</h1>
<h2 class="landing-headline">Your personal space.</h2>
<p class="landing-description">Apps, mail and an assistant, together.</p>
<div class="form-actions"><a class="btn" href="/signup">Get started</a></div>
` + landingCanvas() + `</section>
<section class="landing-introduction"><h2>A space of your own</h2>
<p>Open apps for everyday tasks, read your mail or ask Micro for help. Create your own apps and share them by link.</p>
<p>Mu is open source and runs on your own server, with your own domain and data.</p>
<p><a href="/install">Install Mu</a></p></section>`
}
