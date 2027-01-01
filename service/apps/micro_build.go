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
	intro := `<p>Studio builds a private app from your brief. You can then attach agents and workflows.</p>`
	if id := r.URL.Query().Get("retry"); id != "" && r.URL.Path == "/studio" {
		if j, err := readBuild(id, acc.ID); err == nil && j.State == "failed" {
			description = htmlpkg.EscapeString(j.Prompt)
			connections = j.Connections
		}
	} else if r.URL.Path == "/studio" && r.URL.Query().Get("view") == "new-app" {
		starter := r.URL.Query().Get("starter")
		if brief := starterBriefs[starter]; brief != "" {
			description = htmlpkg.EscapeString(brief)
			if example, ok := starterCopies[starter]; ok && acc.Admin {
				intro = `<h3>` + htmlpkg.EscapeString(example.name) + `</h3><p>` + htmlpkg.EscapeString(example.description) + `</p><form method="post" action="/apps/new" class="form-actions">` + app.CSRFField(auth.CSRFToken(r)) + `<button class="btn" name="starter_copy" value="` + htmlpkg.EscapeString(starter) + `">Create private copy</button></form><p>Uses the tested XYZ app. Requires access to GitHub. Uses no AI credits. No schedules or permissions are copied.</p><h3>Generate a variation</h3><p>Edit the brief below to build with your configured model.</p>`
			} else {
				intro += `<p>Adapt this XYZ brief before generating your app. No accounts or permissions are copied.</p>`
			}
		} else {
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
	}
	body := intro + `<form method="POST" action="/apps/generate" class="form record-editor">` + app.CSRFField(auth.CSRFToken(r)) + `<input type="hidden" name="request_key" value="` + uuid.New().String() + `"><label class="field-label">Describe your project. Who is it for and what should it do?<textarea name="description" rows="5" required maxlength="8000" placeholder="A number bonds game for my six-year-old, with spoken hints and a choice of difficulty">` + description + `</textarea></label>` + connectionFields(connections) + actions + `</form><a href="/developers#build-apps">Build with another assistant</a>`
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

// Reviewed snapshots of the XYZ project briefs. Never accept an arbitrary fetch URL.
var starterBriefs = map[string]string{
	"atlas":   "Build Atlas, a mobile map for finding a place, planning a journey and checking the destination. Start in London without requesting device location. Use a full map next to a narrow panel on desktop and above it at 320px. Offer Explore, Directions and Saved.\n\nUse native HTML and JavaScript. Position visible 256px Web Mercator image tiles from /maps/tiles/world/{z}/{x}/{y}.png with integer zoom 2–19, longitude wrapping and latitude clamping. Credit OpenStreetMap contributors. Support pan, zoom, recenter and dropping a pin. Keep text results usable when tiles fail.\n\nUse mu.service('places','Geocode',{address}). Parse the final “ — latitude, longitude” from response.text. Accept coordinate inputs. For mu.service('routes','Directions',{from,to,mode}) support walk, cycle, drive and transit. Replace names with from_lat/from_lon or to_lat/to_lon for pins. Render summary and instructions safely as text. Fit the returned shape of {Lat,Lon} points to the map, clear stale routes and label estimates without drawing invented lines. Show nearby stops with mu.service('transit','Nearby',{lat,lon}).text and local conditions with mu.service('weather','Forecast',{lat,lon}).summary after awaiting the responses.\n\nPersist named places privately with mu.store.get('atlas.places') and mu.store.set('atlas.places',JSON.stringify(places)). Keep search usable without storage. No external scripts, tracking, location sharing or background work. Test mobile layout, unavailable services, reversed journeys and saved places after reload.",
	"brief":   "# Reader\n\nLead with the edition date, question and a short synthesis. Give each story an original headline, context, source link and Save button. Make the edition readable when services fail. Provide a timestamp for market data, omit stale or missing numbers and keep the live headline list distinct from the dated editorial selection. Use viewer storage for saves and topic choice. Treat all service strings as untrusted text. Accept only HTTPS article links.\n\nCheck phone and desktop layout, topic changes, persistence, duplicate tracking links, malformed storage and denied service access. A refresh must preserve the editorial edition.\n",
	"circles": "# Community\n\nAsk before loading group names. Present All and Pinned, name search and direct actions for chat, events, members and agents. Keep private planning prompts in memory. Let viewers select text and decide whether to send it in native chat. Link new users to group creation and invitations. Clear the displayed list on refresh and offer native navigation if access fails.\n",
	"pulse":   "# Social reader\n\nRead mu.social().threads on open and refresh. Separate For you, Following, Explore and Saved. Keep preferences in viewer storage. Never store copies of a removed post. Render text literally and links with explicit protocols. Use the platform thread URL for replies. Provide a visible public preview before Social.Post, preserve unconfirmed drafts and never retry automatically. Summarise only on an explicit request with a cost notice.\n",
	"reel":    "# Reel\n\nBuild a private, mobile-first Micro app. Put Picks and Saved next to the name, with video search underneath. Lead with a widescreen thumbnail, the edition question, date, channel, title and one sentence explaining the choice. Follow with two compact selections and at most five live suggestions. End there.\n\nRead a JSON edition from the edition script in index.html. Keep the curated picks available if Video.List fails. Use Video.Search only on submit. Validate video IDs, render text literally and use /video/thumb?id= for artwork. Call mu.media.play on a viewer gesture. Keep saves and hidden IDs in the viewer's library key. Disable writes if the initial read fails.\n\nCheck at 320px and desktop widths. Save, reload, remove, hide and restore. Check an empty topic, a failed search, and Back to app from the player. Changing edition must preserve the library.\n",
	"scout":   "Find jobs from Web.Jobs by multiple titles and locations. Keep filters and shortlist in viewer storage. Offer optional AI ranking by a skills summary only on request. Separate News.List signals from advertised roles and link to original sources. Never apply or contact employers.\n",
	"town":    "# Local\n\nProvide a manually selected town and up to ten private pins. Filter the latest Social page and recent News batch locally. Label the limited coverage and show a useful empty state. Places requires explicit search. Review a notice with its exact town prefix and public visibility before Social.Post. Do not retry on ambiguous failures.\n",
	"wave":    "# Radio\n\nLead with the programme question and a single play button. Show the running order and one listening note per segment. A segment starts the remaining sequence. Use Micro media.play with audio enabled and an ordered ID and title queue on a viewer gesture. Provide explicit queue controls and an optional recent-video import. Preserve listening if storage is unavailable. Display all service text literally.\n",
}
