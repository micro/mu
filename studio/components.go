package studio

import (
	"context"
	"html"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"mu/agent"
	"mu/internal/api"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/service"
	"mu/internal/userdb"
	"mu/service/apps"
	"mu/service/web"
)

// Membership is private organisational metadata. Linking never grants access.
const projectsNS = "studio/projects"

var componentsMu sync.Mutex

type part struct{ key, name, href string }

func parts(owner string, item apps.SavedApp) ([]part, error) {
	var list apps.CollectionResponse
	if err := (apps.Server{}).Collection(service.WithAccount(context.Background(), owner), &apps.CollectionRequest{}, &list); err != nil {
		return nil, err
	}
	var out []part
	for _, a := range list.Items {
		if a.ProjectID != "" && a.ProjectID != item.ProjectID {
			out = append(out, part{"app/" + a.ProjectID, "App · " + a.Name, "/apps/" + url.PathEscape(a.Slug)})
		}
	}
	for _, a := range agent.Agents(owner) {
		out = append(out, part{"agent/" + a.ID, "Agent · " + a.Name, agent.Path(owner, a.ID)})
	}
	flows, _, err := agent.ListWorkflows(owner)
	if err != nil {
		return nil, err
	}
	for _, f := range flows {
		out = append(out, part{"workflow/" + f.Ref, "Workflow · " + f.Name, workflowURL + "&workflow=" + url.QueryEscape(f.Ref)})
	}
	return out, nil
}

func membership(owner, id string) (string, map[string]bool, error) {
	rows, err := userdb.List(projectsNS, owner, "links", "own", map[string]any{"project": id}, "", "", 1)
	selected := map[string]bool{}
	if err != nil || len(rows) == 0 {
		return "", selected, err
	}
	for _, key := range strings.Split(requestText(rows[0], "links"), "\n") {
		selected[key] = true
	}
	return rows[0].ID, selected, nil
}

func components(owner string, item apps.SavedApp, csrf string) string {
	if item.ProjectID == "" {
		return ""
	}
	choices, err := parts(owner, item)
	_, selected, e := membership(owner, item.ProjectID)
	if err != nil || e != nil {
		return "<p>Project components unavailable.</p>"
	}
	var links, options strings.Builder
	hasAutomation := false
	for _, p := range choices {
		checked := ""
		if selected[p.key] {
			checked = " checked"
			hasAutomation = hasAutomation || strings.HasPrefix(p.key, "agent/") || strings.HasPrefix(p.key, "workflow/")
			links.WriteString(`<p><a href="` + html.EscapeString(p.href) + `">` + html.EscapeString(p.name) + `</a></p>`)
		}
		options.WriteString(`<label class="check-label"><input type="checkbox" name="part" value="` + html.EscapeString(p.key) + `"` + checked + `>` + html.EscapeString(p.name) + `</label>`)
	}
	if !hasAutomation {
		links.WriteString(`<p class="text-muted">No agents or workflows linked to this project.</p>`)
	}
	return `<section class="record-card"><h2>Components</h2><p>App · ` + html.EscapeString(item.Name) + `</p>` + links.String() + `<details><summary>Link components</summary><p>Links do not grant access or run workflows.</p><form class="form" method="post" action="/studio?view=components">` + csrf + `<input type="hidden" name="slug" value="` + html.EscapeString(item.Slug) + `">` + options.String() + `<button>Save links</button></form></details></section>`
}

func saveComponents(w http.ResponseWriter, r *http.Request, acc *auth.Account) {
	r.Body = http.MaxBytesReader(w, r.Body, 32768)
	if auth.TokenFromRequest(r) != nil || r.Header.Get("Authorization") != "" || r.Header.Get(api.TokenHeader) != "" || r.ParseForm() != nil || !auth.StrictCSRF(r) {
		app.Forbidden(w, r, "Sign in again.")
		return
	}
	item, _, ok := apps.StudioReview(acc.ID, r.PostForm.Get("slug"))
	if !ok || item.ProjectID == "" {
		http.NotFound(w, r)
		return
	}
	choices, err := parts(acc.ID, item)
	if err != nil {
		app.Error(w, r, 503, "Components unavailable")
		return
	}
	valid := map[string]bool{}
	for _, p := range choices {
		valid[p.key] = true
	}
	keys := r.PostForm["part"]
	for _, key := range keys {
		if !valid[key] || strings.ContainsAny(key, "\r\n") {
			app.BadRequest(w, r, "Invalid component")
			return
		}
		delete(valid, key)
	}
	componentsMu.Lock()
	defer componentsMu.Unlock()
	id, _, err := membership(acc.ID, item.ProjectID)
	fields := map[string]any{"project": item.ProjectID, "links": strings.Join(keys, "\n")}
	if err == nil {
		if id == "" {
			_, err = userdb.Create(projectsNS, acc.ID, "links", fields, false)
		} else {
			_, err = userdb.Update(projectsNS, acc.ID, "links", id, fields, false)
		}
	}
	if err != nil {
		app.Error(w, r, 503, "Could not save links")
		return
	}
	http.Redirect(w, r, "/studio?view=review&slug="+url.QueryEscape(item.Slug), 303)
}

func init() {
	agent.ProjectSummaryFunc = func(owner, slug string) string {
		summary := apps.ProjectSummary(owner, slug)
		if strings.Contains(summary, `"web.jobs"`) {
			summary += " " + web.CachedJobSummary()
		}
		if summary != "" {
			if status := videoSourceStatus(owner, slug); status != "" {
				summary += " " + status
			}
		}
		return summary
	}
}
