// Package apps composes the launcher and Studio handoff. The Apps service
// retains data, authorization, rendering and sandbox endpoints.
package apps

import (
	"mu/internal/app"
	catalog "mu/service/apps"
	"net/http"
)

func Handler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet && r.URL.Path == "/apps/generate" && !app.WantsJSON(r) {
		http.Redirect(w, r, "/studio?view=new-app", http.StatusSeeOther)
		return
	}
	catalog.Handler(w, r)
}
