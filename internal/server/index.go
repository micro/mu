package server

import (
	"mu/home"
	"mu/internal/site"
	"net/http"
)

func IndexHandler(w http.ResponseWriter, r *http.Request) {
	if mucpRootRequest(r) {
		MUCPHandler(w, r)
		return
	}
	home.PublicHandler(w, r, site.HostedWorkspace(r))
}
