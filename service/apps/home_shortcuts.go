package apps

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"html"
	"net/http"
	"os"
	"slices"
	"sync"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/data"
)

const maxHomeShortcuts = 24

// These are per-account references, not copies of apps. Using the app ID keeps
// a deleted app from being replaced on Home by a different app with that slug.
var homeShortcutsMu sync.Mutex

func shortcutKey(account string) string {
	return fmt.Sprintf("app-home/%x.json", sha256.Sum256([]byte(account)))
}

func readHomeShortcuts(account string) ([]string, error) {
	var ids []string
	err := data.LoadJSON(shortcutKey(account), &ids)
	if errors.Is(err, os.ErrNotExist) {
		return starterHomeIDs(account), nil
	}
	return ids, err
}

// A missing preference means an uncustomised Home. These are references to
// existing released public apps, not installations or new account records.
// Once a person adds or removes a shortcut, the resulting list is saved even
// if it is empty; later catalogue changes must not undo that choice.
func starterHomeIDs(account string) []string {
	if account == "" {
		return nil
	}
	mutex.RLock()
	defer mutex.RUnlock()
	ids := make([]string, 0, 6)
	for _, source := range []string{"shopping-list", "meal-planner", "whiteboard", "kanban", "focus-timer", "pdf-editor"} {
		var best *App
		for _, a := range apps {
			managed := isManagedXYZ(a) && a.Installation.Slug == source
			legacy := (a.AuthorID == auth.OperatorID || a.AuthorID == "asim") && (a.Slug == source || a.Slug == "xyz-"+source)
			if (!managed && !legacy) || a.ID == "" || a.Official || a.paid() || !catalogueVisible(a) || a.offersItems() || duplicateXYZLocked(a) {
				continue
			}
			if best == nil || a.Slug == source || best.Slug != source && a.Slug < best.Slug {
				best = a
			}
		}
		if best != nil {
			ids = append(ids, best.ID)
		}
	}
	return ids
}

func canKeepOnHome(a *App, account string) bool {
	return a != nil && a.ID != "" && account != "" && !a.paid() &&
		(a.AuthorID == account || (!a.Official && catalogueVisible(a)))
}

func HomeShortcuts(account string) ([]App, error) {
	if account == "" {
		return nil, nil
	}
	ids, err := readHomeShortcuts(account)
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	mutex.RLock()
	defer mutex.RUnlock()
	byID := make(map[string]App, len(ids))
	for _, a := range apps {
		if canKeepOnHome(a, account) && slices.Contains(ids, a.ID) {
			byID[a.ID] = *a
		}
	}
	out := make([]App, 0, len(byID))
	for _, id := range ids {
		if a, ok := byID[id]; ok {
			out = append(out, a)
			delete(byID, id)
		}
	}
	return out, nil
}

func homeShortcutApp(slug, account string) (App, bool) {
	mutex.RLock()
	defer mutex.RUnlock()
	if a := apps[slug]; canKeepOnHome(a, account) {
		return *a, true
	}
	return App{}, false
}

func appNavigation(r *http.Request, slug, account, title, edit, actions string) string {
	navigation := `<nav class="section-actions app-home-bar" aria-label="App navigation"><div><a href="/apps">Apps</a>` + edit + `</div><span class="record-title truncate" role="heading" aria-level="1">` + html.EscapeString(title) + `</span><div>` + actions
	a, ok := homeShortcutApp(slug, account)
	if !ok {
		return navigation + `</div></nav>`
	}
	ids, err := readHomeShortcuts(account)
	if err != nil {
		return navigation + `</div></nav>`
	}
	action, label, suffix := "add", "Pin", " to Home"
	if slices.Contains(ids, a.ID) {
		action, label, suffix = "remove", "Unpin", " from Home"
	}
	return navigation + `<form method="POST" action="/apps/` +
		html.EscapeString(a.Slug) + `/home">` + app.CSRFField(auth.CSRFToken(r)) +
		`<button type="submit" name="shortcut" value="` + action + `" aria-label="` + label + suffix + `">` + label + `</button></form></div></nav>`
}

// shortcutControl is rendered beside Open on app listings. The normal form
// redirects to its known collection; the shared JS keeps search/filter state
// in place by requesting the same mutation as JSON.
func shortcutControl(a *App, account string, ids []string, csrf, collection string) string {
	if !canKeepOnHome(a, account) {
		return ""
	}
	action, label, full := "add", "Pin", "Pin to Home"
	if slices.Contains(ids, a.ID) {
		action, label, full = "remove", "Unpin", "Unpin from Home"
	}
	return `<form method="POST" action="/apps/` + html.EscapeString(a.Slug) + `/home" data-home-shortcut-form>` +
		app.CSRFField(csrf) + `<input type="hidden" name="return" value="` + html.EscapeString(collection) + `"><button type="submit" class="btn btn-quiet" name="shortcut" value="` + action + `" title="` + full + `" aria-label="` + full + `">` + label + `</button></form>`
}

func handleHomeShortcut(w http.ResponseWriter, r *http.Request, slug string) {
	w.Header().Set("Cache-Control", "private, no-store")
	if r.Method != http.MethodPost {
		app.MethodNotAllowed(w, r)
		return
	}
	_, viewer, err := auth.RequireSession(r)
	if err != nil {
		app.Unauthorized(w, r)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		app.BadRequest(w, r, "Invalid Home action")
		return
	}
	if !auth.StrictCSRF(r) {
		app.Forbidden(w, r, "Reload the app and try again.")
		return
	}
	action := r.PostFormValue("shortcut")
	if action != "add" && action != "remove" {
		app.BadRequest(w, r, "Invalid Home action")
		return
	}
	a, ok := homeShortcutApp(slug, viewer.ID)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if err := setHomeShortcut(viewer.ID, a.ID, action == "add"); err != nil {
		if errors.Is(err, errHomeFull) {
			app.BadRequest(w, r, "Home is full. Remove an app from Home and try again.")
		} else {
			app.Error(w, r, http.StatusInternalServerError, "Couldn't update Home. Try again.")
		}
		return
	}
	if app.WantsJSON(r) {
		app.RespondJSON(w, map[string]bool{"pinned": action == "add"})
		return
	}
	target := "/apps/" + a.Slug
	switch r.PostFormValue("return") {
	case "home":
		target = "/home?view=apps"
	case "explore":
		target = "/apps"
	case "mine":
		target = "/apps?view=mine"
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

var errHomeFull = errors.New("too many Home shortcuts")

func setHomeShortcut(account, id string, add bool) error {
	homeShortcutsMu.Lock()
	defer homeShortcutsMu.Unlock()
	ids, err := readHomeShortcuts(account)
	if err != nil {
		return err
	}
	i := slices.Index(ids, id)
	if add && i == -1 {
		// Discard dead references so deleted and unpublished apps can't fill
		// up Home and leave no way to add something else.
		available := map[string]bool{}
		mutex.RLock()
		for _, a := range apps {
			if canKeepOnHome(a, account) {
				available[a.ID] = true
			}
		}
		mutex.RUnlock()
		ids = slices.DeleteFunc(ids, func(id string) bool { return !available[id] })
		if len(ids) >= maxHomeShortcuts {
			return errHomeFull
		}
		ids = append([]string{id}, ids...)
	} else if !add && i >= 0 {
		ids = slices.Delete(ids, i, i+1)
	} else {
		return nil
	}
	return data.SaveJSON(shortcutKey(account), ids)
}

// Exact app subroute. Don't let a path under a different slug act on Home.
func isHomeShortcutPath(path, slug string) bool {
	return slug != "" && path == "/"+slug+"/home"
}
