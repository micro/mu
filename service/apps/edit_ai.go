package apps

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/event"
	"mu/service/apps/micro"
)

// EditMicroApp applies a natural-language change to an existing app and
// re-renders it.
//
// This edits the stored spec rather than regenerating from the description.
// The difference matters: regeneration only sees the new description, so every
// detail the user does not restate is silently dropped — ask for a colour
// change and lose a field. Editing hands the model the current spec and asks
// for it back changed, so anything the instruction does not mention survives.
//
// The previous state is snapshotted first, so any edit is one click from being
// undone at /apps/<slug>/versions.
func EditMicroApp(accountID, slug, instruction string) (*App, error) {
	instruction = strings.TrimSpace(instruction)
	if instruction == "" {
		return nil, fmt.Errorf("say what you want changed")
	}

	if err := checkAppSafety(instruction); err != nil {
		return nil, err
	}
	mutex.RLock()
	a := apps[slug]
	var original *micro.Spec
	var updated time.Time
	if a != nil {
		original, updated = a.Spec, a.UpdatedAt
	}
	mutex.RUnlock()
	if a == nil {
		return nil, fmt.Errorf("app not found")
	}
	// Ownership is checked here rather than trusted from the caller, so every
	// path (web form, API, agent tool) enforces it identically.
	if a.AuthorID != accountID {
		return nil, fmt.Errorf("only the author can edit this app")
	}
	if original == nil {
		return nil, fmt.Errorf("this app was built before edits were supported — fork it to get an editable copy")
	}

	spec, err := micro.Edit(original, instruction)
	if err != nil {
		return nil, err
	}
	html, err := micro.Render(spec)
	if err != nil {
		return nil, fmt.Errorf("the change did not produce a working app: %w", err)
	}

	if err := reviewLegacyGeneratedApp(accountID, instruction, written{Title: spec.Title, HTML: html}); err != nil {
		return nil, err
	}
	mutex.Lock()
	if apps[slug] != a || a.Spec != original || !a.UpdatedAt.Equal(updated) {
		mutex.Unlock()
		return nil, fmt.Errorf("This app changed while Micro was editing it. Reload to see the latest version before trying again.")
	}
	snapshotVersion(a, summarise(instruction))
	a.Spec = spec
	a.HTML = html
	if title := strings.TrimSpace(spec.Title); title != "" {
		a.Name = title
	}
	if icon := emojiSVG(spec.Emoji); icon != "" {
		a.Icon = icon
	}
	a.UpdatedAt = time.Now()
	moderation := *a
	mutex.Unlock()
	save()
	if moderation.Public {
		publishModerationReference(moderation)
	}

	app.Log("apps", "Edited app %q for %s: %s", slug, accountID, instruction)
	event.Publish(event.Event{Type: "apps_updated"})
	return a, nil
}

// summarise trims an instruction down to a version label.
func summarise(instruction string) string {
	s := strings.Join(strings.Fields(instruction), " ")
	if len(s) > 60 {
		s = s[:57] + "..."
	}
	return s
}

// Only active web edits have progress. Never store prompts or generated code here.
type editKey struct{ owner, slug string }

var activeEdits sync.Map // editKey -> string

// handleAIEdit serves POST /apps/{slug}/ai-edit. Credits are charged by the
// wallet middleware, which maps this path to app_edit.
func handleAIEdit(w http.ResponseWriter, r *http.Request, slug string) {
	if r.Method != "POST" {
		app.MethodNotAllowed(w, r)
		return
	}
	_, acc, err := auth.RequireSession(r)
	if err != nil {
		app.Unauthorized(w, r)
		return
	}

	instruction := strings.TrimSpace(r.FormValue("instruction"))
	if instruction == "" && app.SendsJSON(r) {
		var req struct {
			Instruction string `json:"instruction"`
		}
		if err := app.DecodeJSON(r, &req); err == nil {
			instruction = strings.TrimSpace(req.Instruction)
		}
	}

	// EditApp rather than EditMicroApp: an app written as a document is edited
	// as a document, and this door should not have to know which kind it has.
	key := editKey{acc.ID, slug}
	if _, busy := activeEdits.LoadOrStore(key, "Applying your change…"); busy {
		app.Error(w, r, http.StatusConflict, "An edit is already running for this app.")
		return
	}
	defer activeEdits.Delete(key)
	a, err := editAppWithProgress(acc.ID, slug, instruction, func(status string) { activeEdits.Store(key, status) })
	if err != nil {
		app.Error(w, r, http.StatusBadRequest, err.Error())
		return
	}

	if app.WantsJSON(r) || app.SendsJSON(r) {
		mutex.RLock()
		result := *a
		mutex.RUnlock()
		if r.Header.Get("X-App-Editor") == "1" {
			// The editor already has the metadata. Avoid sending every prior version.
			app.RespondJSON(w, map[string]any{"html": result.HTML, "name": result.Name, "icon": result.Icon})
			return
		}
		app.RespondJSON(w, &result)
		return
	}
	http.Redirect(w, r, "/apps/"+a.Slug+"/edit", http.StatusSeeOther)
}
