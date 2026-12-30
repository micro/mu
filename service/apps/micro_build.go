package apps

import (
	"context"
	"fmt"
	htmlpkg "html"
	"net/http"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/event"
	"mu/internal/quota"
	"mu/service/apps/micro"

	"github.com/google/uuid"
)

// BuildMicroApp turns a natural-language description into a saved app using the
// constrained micro-app generator: the model emits a small JSON spec, and a
// deterministic renderer builds a guaranteed-working app. Unlike the old
// free-form builder, there is no model-authored markup to break.
func BuildMicroApp(description, authorID, authorName string) (*App, error) {
	if err := checkAppSafety(description); err != nil {
		return nil, err
	}
	spec, err := micro.Generate(description)
	if err != nil {
		return nil, err
	}
	html, err := micro.Render(spec)
	if err != nil {
		return nil, err
	}

	name := strings.TrimSpace(spec.Title)
	if name == "" {
		name = "App"
	}
	if err := reviewLegacyGeneratedApp(authorID, description, written{Title: name, HTML: html}); err != nil {
		return nil, err
	}
	slug := slugify(name)
	if len(slug) < 3 {
		slug = "app-" + slug
	}

	mutex.RLock()
	base := slug
	for i := 2; slugTaken(slug); i++ {
		slug = fmt.Sprintf("%s-%d", base, i)
	}
	mutex.RUnlock()

	now := time.Now()
	a := &App{
		ID:          uuid.New().String(),
		Slug:        slug,
		Name:        name,
		Description: strings.TrimSpace(description),
		AuthorID:    authorID,
		Author:      authorName,
		Icon:        emojiSVG(spec.Emoji),
		HTML:        html,
		Spec:        spec,
		Tags:        spec.Type,
		Public:      false,
		CreatedAt:   now,
		UpdatedAt:   now,
	}

	mutex.Lock()
	snapshotVersion(a, "Initial version")
	apps[slug] = a
	mutex.Unlock()
	save()

	app.Log("apps", "Built micro-app %q (%s) for %s", name, spec.Type, authorID)
	event.Publish(event.Event{Type: "apps_updated"})
	return a, nil
}

// emojiSVG wraps an emoji in a minimal SVG so it can serve as an app icon.
// Falls back to the default icon when no emoji is given.
func emojiSVG(emoji string) string {
	emoji = strings.TrimSpace(emoji)
	if emoji == "" {
		return ""
	}
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32" width="32" height="32"><text x="16" y="23" font-size="22" text-anchor="middle">%s</text></svg>`,
		htmlpkg.EscapeString(emoji))
}

// handleMicroGenerate processes a "describe an app" request (POST) — it generates a
// micro-app from the description and redirects to the new app.
func handleMicroGenerate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost && r.Method != http.MethodGet {
		app.MethodNotAllowed(w, r)
		return
	}
	_, acc, err := auth.RequireSession(r)
	if err != nil {
		app.Unauthorized(w, r)
		return
	}

	if r.Method == http.MethodGet {
		auth.SetCSRFCookie(w, r)
		body := BuildForm(r, acc)
		app.Respond(w, r, app.Response{Title: "Generate an app", BodyClass: "studio-page", HTML: app.EditorPage("/apps", "Apps", `<section class="record-card">`+body+`</section>`)})
		return
	}

	// Credits for generation are charged by the wallet middleware
	// (walletOpForPath maps /apps/generate -> app_build).

	description := strings.TrimSpace(r.FormValue("description"))
	if description == "" {
		app.Error(w, r, http.StatusBadRequest, "Describe what you want the app to do")
		return
	}

	services := r.PostForm["app_service"]
	sort.Strings(services)
	c := buildConnections{Services: strings.Join(services, ","), Method: r.PostFormValue("app_method"), Agent: r.PostFormValue("app_agent") == "micro"}
	j, err := submitConnectedBuild(description, acc.ID, r.PostFormValue("request_key"), c)
	if err != nil {
		app.Error(w, r, http.StatusBadRequest, err.Error())
		return
	}
	if app.WantsJSON(r) || app.SendsJSON(r) {
		app.RespondJSON(w, buildStatus(j))
		return
	}
	http.Redirect(w, r, "/apps/builds/"+j.ID, http.StatusSeeOther)
}

// Pin reviewed text. Query parameters never select a network destination.
const expenseDefinition = "https://raw.githubusercontent.com/micro/xyz/d9d290e4599fcb33689c37eaa14f433d5f5ab1dd/definitions/apps/expense-tracker/APP.md"

// BuildForm keeps Studio and Apps on the same generation and billing path.
func BuildForm(r *http.Request, acc *auth.Account) string {
	return buildForm(r, acc, fetchCatalog)
}

func buildForm(r *http.Request, acc *auth.Account, fetch catalogFetch) string {
	actions := buildActions(0, 0)
	if quota.Charging() && !acc.Admin && !acc.Agent {
		actions = buildActions(quota.OperationCost(quota.OpAppBuild), quota.Available(acc.ID))
	}
	var connections buildConnections
	description := ""
	intro := `<p>Your app starts private. Try it before you share it.</p>`
	if id := r.URL.Query().Get("retry"); id != "" && r.URL.Path == "/studio" {
		if j, err := readBuild(id, acc.ID); err == nil && j.State == "failed" {
			description = htmlpkg.EscapeString(j.Prompt)
			connections = j.Connections
		}
	} else if r.URL.Path == "/studio" && r.URL.Query().Get("view") == "new-app" {
		switch r.URL.Query().Get("definition") {
		case "":
			intro += `<p>Start from XYZ · <a href="/studio?view=new-app&amp;definition=expense-tracker">Expense Tracker</a></p>`
		case "expense-tracker":
			ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
			defer cancel()
			raw, err := fetch(ctx, expenseDefinition, 8000)
			text := strings.TrimSpace(string(raw))
			source := `<a href="` + expenseDefinition + `">APP.md</a>`
			if err != nil || len(raw) > 8000 || !utf8.Valid(raw) || !strings.HasPrefix(text, "# Expense Tracker\n") {
				intro += `<p>Could not load Expense Tracker. Copy the instructions from ` + source + ` or <a href="/studio?view=new-app">start blank</a>.</p>`
			} else {
				description = htmlpkg.EscapeString(text)
				intro += `<p>Expense Tracker · ` + source + ` from XYZ. Edit the instructions before generating your copy.</p>`
			}
		}
	}
	body := intro + `<form method="POST" action="/apps/generate" class="form record-editor">` + app.CSRFField(auth.CSRFToken(r)) + `<input type="hidden" name="request_key" value="` + uuid.New().String() + `"><label class="field-label">What should the app do?<textarea name="description" rows="5" required maxlength="8000" placeholder="A number bonds game for my six-year-old, with spoken hints and a choice of difficulty">` + description + `</textarea></label>` + connectionFields(connections) + actions + `</form><a href="/developers#build-apps">Build with another assistant</a>`
	if acc.Admin {
		body += `<p><a href="/apps/new">New app from HTML</a></p>`
	}
	return body
}

func buildActions(cost, available int) string {
	const generate = `<button type="submit">Generate app</button>`
	if cost <= 0 {
		return `<div class="form-actions">` + generate + `</div>`
	}
	price := fmt.Sprintf("<p>%d credits per build. You have %d available. Connected services may have separate usage costs.</p>", cost, available)
	if available < cost {
		return price + `<p>Add credit to generate this app.</p><div class="form-actions"><a class="btn" href="/account/topup">Add credit</a></div>`
	}
	return price + `<div class="form-actions">` + generate + `<a href="/account/topup">Add credit</a></div>`
}
