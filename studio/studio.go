// Package studio provides the signed-in workspace for creating apps and agents.
package studio

import (
	"net/http"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/service/apps"
)

func Handler(w http.ResponseWriter, r *http.Request) {
	_, acc, err := auth.RequireSession(r)
	if err != nil {
		app.RedirectToLogin(w, r)
		return
	}
	if r.Method != http.MethodGet {
		app.MethodNotAllowed(w, r)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	auth.SetCSRFCookie(w, r)
	body := `<div class="section-body">
<h1>Studio</h1>
<section class="record-card"><h2>Build an app</h2>` + apps.BuildForm(r, acc.Admin) + `</section>
<section class="record-card"><h2>Create an agent</h2>
<p>Give your agent instructions and choose the services it can use.</p>
<div class="form-actions"><a class="btn" href="/agent/new">New agent</a><a href="/services">Explore services</a></div></section>
<p>Find your work in <a href="/apps">Apps</a> and <a href="/agents">Agents</a>.</p>
</div>`
	app.Respond(w, r, app.Response{Title: "Studio", HTML: body})
}
