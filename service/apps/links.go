package apps

import (
	"mu/internal/app"
	"net/http"
)

type appLink struct {
	Slug string `json:"slug"`
	URL  string `json:"url"`
}

// Resolution never launches an app, reveals a private installation or checks
// out a purchase. The ordinary app route checks access again on navigation.
func resolveLink(slug string) *appLink {
	if !slugRe.MatchString(slug) {
		return nil
	}
	mutex.RLock()
	defer mutex.RUnlock()
	a := apps[slug]
	if a == nil {
		a = aliasTarget(slug)
	}
	if a == nil || !a.Public || a.Unlisted || a.paid() {
		return nil
	}
	canonical := shareSlugLocked(a.Slug)
	if !slugRe.MatchString(canonical) {
		return nil
	}
	return &appLink{canonical, "/apps/" + canonical}
}

func resolveHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		app.MethodNotAllowed(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	app.RespondJSON(w, resolveLink(r.URL.Query().Get("slug")))
}
