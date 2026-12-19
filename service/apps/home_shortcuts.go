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
		return nil, nil
	}
	return ids, err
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

func appNavigation(r *http.Request, slug, account, title, actions string) string {
	navigation := `<nav class="section-actions app-home-bar" aria-label="App navigation"><a href="/apps">Apps</a><span class="record-title truncate" role="heading" aria-level="1">` + html.EscapeString(title) + `</span>` + actions
	a, ok := homeShortcutApp(slug, account)
	if !ok {
		return navigation + `</nav>`
	}
	ids, err := readHomeShortcuts(account)
	if err != nil {
		return navigation + `</nav>`
	}
	action, label, suffix := "add", "Pin", " to Home"
	if slices.Contains(ids, a.ID) {
		action, label, suffix = "remove", "Unpin", " from Home"
	}
	return navigation + `<form method="POST" action="/apps/` +
		html.EscapeString(a.Slug) + `/home">` + app.CSRFField(auth.CSRFToken(r)) +
		`<button type="submit" class="btn btn-quiet" name="shortcut" value="` + action + `" aria-label="` + label + suffix + `">` + label + `<span>` + suffix + `</span></button></form></nav>`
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
	http.Redirect(w, r, "/apps/"+a.Slug, http.StatusSeeOther)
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
