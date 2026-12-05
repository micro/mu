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

// The public front door leads to apps before asking someone to sign in.
func landingHTML() string {
	return `<section class="landing-introduction">
<h1>Micro</h1>
<p class="landing-tagline">Your personal space.</p>
<h2 class="landing-headline">Small apps for everyday life.</h2>
<p class="landing-description">Keep a shopping list, learn something together, or use Micro to make an app of your own. Mail and reminders are there when you need them.</p>
<div class="form-actions"><a class="btn" href="/apps">Try an app</a><a class="btn" href="/install">Run Mu yourself</a><a href="/home">Open my space</a></div>
</section>`
}
