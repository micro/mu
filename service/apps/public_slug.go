package apps

import (
	"fmt"
	"mu/internal/app"
	"net/http"
	"strings"
)

// Generated apps keep the original slug for private previews, SDK storage,
// pins and work records. Public links use a stable name allocated once.
// Call the lookup and allocation helpers with the apps lock held.
func aliasTarget(slug string) *App {
	if slug != "" {
		for _, a := range apps {
			if a.PublicSlug == slug {
				return a
			}
		}
	}
	return nil
}

func slugTaken(slug string) bool {
	return apps[slug] != nil || aliasTarget(slug) != nil
}

func assignPublicSlug(a *App) {
	if !a.Public || a.PublicSlug != "" || a.Slug != "build-"+a.ID {
		return
	}
	base := slugify(a.Name)
	if len(base) < 3 || base == "new" || base == "generate" || base == "builds" {
		base = strings.TrimRight("app-"+base, "-")
	}
	slug := base
	for i := 2; slugTaken(slug); i++ {
		suffix := fmt.Sprintf("-%d", i)
		slug = strings.TrimRight(base[:min(len(base), 50-len(suffix))], "-") + suffix
	}
	a.PublicSlug = slug
}

func shareSlug(slug string) string {
	mutex.RLock()
	defer mutex.RUnlock()
	return shareSlugLocked(slug)
}

func shareSlugLocked(slug string) string {
	if a := apps[slug]; a != nil && a.Public && a.PublicSlug != "" {
		return a.PublicSlug
	}
	return slug
}

// Only the public landing URL has an alias. Management and storage routes
// continue to use the original identity. Recheck visibility on every request.
func servePublicLink(w http.ResponseWriter, r *http.Request, slug string) bool {
	mutex.RLock()
	a := apps[slug]
	target, redirect := "", ""
	if a == nil {
		if match := aliasTarget(slug); match != nil && match.Public {
			target = match.Slug
		}
	} else if catalogueVisible(a) && a.PublicSlug != "" {
		redirect = a.PublicSlug
	}
	mutex.RUnlock()
	if redirect != "" && !r.URL.Query().Has("raw") && !r.URL.Query().Has("widget") && !app.WantsJSON(r) {
		u := *r.URL
		u.Path = "/apps/" + redirect
		w.Header().Set("Cache-Control", "private, no-store")
		http.Redirect(w, r, u.RequestURI(), http.StatusFound)
		return true
	}
	if target != "" {
		if app.WantsJSON(r) {
			handleView(w, r, target)
		} else {
			handleApp(w, r, target)
		}
		return true
	}
	return false
}
