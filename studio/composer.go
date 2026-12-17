package studio

import (
	"errors"
	"html"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"mu/agent"
	"mu/internal/api"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/quota"
	"mu/service/events"
)

func agentsHTML(acc *auth.Account) string {
	newURL := "/studio?view=agents&new=1"
	if acc.Admin {
		newURL = "/agent/new"
	}
	var b strings.Builder
	b.WriteString(`<div class="page-stack"><h2>My agents</h2>` + app.CollectionControls("", app.ActionLink(newURL, "New agent"), ""))
	agents := agent.Agents(acc.ID)
	if len(agents) == 0 {
		b.WriteString(app.Empty("Create an agent with a specific purpose and the services it needs."))
	}
	b.WriteString(`<div class="card-grid">`)
	for _, a := range agents {
		path := html.EscapeString(agent.Path(acc.ID, a.ID))
		b.WriteString(`<section class="record-card section-stack"><h3><a class="record-title" href="` + path + `">` + html.EscapeString(a.Name) + `</a></h3>`)
		if a.Description != "" {
			b.WriteString(`<p>` + html.EscapeString(a.Description) + `</p>`)
		}
		b.WriteString(`<div class="form-actions"><a href="` + path + `">Open chat</a>`)
		if acc.Admin {
			b.WriteString(`<a href="/agent/new?id=` + html.EscapeString(url.QueryEscape(a.ID)) + `">Edit</a>`)
		}
		b.WriteString(`</div></section>`)
	}
	return b.String() + `</div></div>`
}

func agentEditor(r *http.Request) string {
	tools := agent.AllAgentTools()
	sort.Slice(tools, func(i, j int) bool { return agent.ToolLabel(tools[i]) < agent.ToolLabel(tools[j]) })
	var b strings.Builder
	if len(tools) == 0 {
		b.WriteString(`<p>No services are available to configure an agent.</p>`)
	} else {
		b.WriteString(`<form method="post" action="/studio?view=agents&amp;new=1" class="form record-editor">` + app.CSRFField(auth.CSRFToken(r)) +
			`<label for="agent-name">Name</label><input id="agent-name" name="name" maxlength="60" required placeholder="Research assistant">
<label for="agent-prompt">Instructions</label><textarea id="agent-prompt" name="prompt" maxlength="8000" rows="4" required placeholder="What should this agent do?"></textarea>
<fieldset><legend>Services</legend><p>Choose only the services this agent needs. At least one is required.</p><div class="card-grid">`)
		for _, tool := range tools {
			b.WriteString(`<label class="check-label"><input type="checkbox" name="services" value="` + html.EscapeString(tool) + `"> ` + html.EscapeString(agent.ToolLabel(tool)) + `</label>`)
		}
		b.WriteString(`</div></fieldset><div class="form-actions"><button type="submit">Create agent</button><a href="/services">Explore services</a></div></form>`)
	}
	return app.EditorPage("/studio?view=agents", "My agents", b.String())
}

// Use the same scoped operation as external assistants. This form never issues
// credentials, changes account permissions, or enables operator-only setup.
func createAgent(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if r.Header.Get("Authorization") != "" || r.Header.Get(api.TokenHeader) != "" {
		app.Forbidden(w, r, "Use a browser session to create an agent here.")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil {
		app.BadRequest(w, r, "Invalid agent form")
		return
	}
	if !auth.StrictCSRF(r) {
		app.Forbidden(w, r, "Refresh Studio before submitting the form.")
		return
	}
	var scope []any
	for _, name := range r.PostForm["services"] {
		scope = append(scope, name)
	}
	_, err := api.Call(r, "agent_create", map[string]any{
		"name": r.PostForm.Get("name"), "prompt": r.PostForm.Get("prompt"), "services": scope,
	})
	if err != nil {
		var failure *api.Failure
		if errors.As(err, &failure) && failure.Status < 500 {
			app.Error(w, r, failure.Status, failure.Message)
		} else {
			app.Error(w, r, http.StatusInternalServerError, "Agent creation failed. Check My agents before retrying.")
		}
		return
	}
	http.Redirect(w, r, "/studio?view=agents", http.StatusSeeOther)
}

func workflowsHTML(owner string) string {
	var b strings.Builder
	b.WriteString(`<div class="page-stack"><section class="record-card"><h2>Workflow templates</h2><p>Workflows are reusable instructions executed by agents. These installed templates run a fixed sequence of agent steps on supplied input. Running or editing a template directly in Studio is not yet available.</p>`)
	catalogue, err := agent.LoadCatalogue()
	if err != nil {
		b.WriteString(`<p>Workflow templates are unavailable. Check the catalogue configuration.</p>`)
	} else {
		var workflows []*agent.Specialist
		for _, item := range catalogue {
			if item.Kind == "workflow" && item.Available() {
				workflows = append(workflows, item)
			}
		}
		sort.Slice(workflows, func(i, j int) bool { return workflows[i].Slug < workflows[j].Slug })
		if len(workflows) == 0 {
			b.WriteString(`<p>No workflow templates are installed. The operator can install agent and workflow definitions from XYZ.</p>`)
		}
		for _, item := range workflows {
			calls := " agent calls"
			if item.Calls == 1 {
				calls = " agent call"
			}
			cost := 0
			if quota.Metered(quota.OpAgentRun) {
				cost = item.Calls * quota.OperationCost(quota.OpAgentRun)
			}
			b.WriteString(`<div class="list-row"><div class="grow"><strong>` + html.EscapeString(item.Name) + `</strong><p>` + html.EscapeString(item.Description) + `</p><div class="text-muted text-sm">` + strconv.Itoa(item.Calls) + calls + ` · ` + strconv.Itoa(cost) + ` credits (standard quote)</div></div></div>`)
		}
	}
	b.WriteString(`<div class="form-actions"><a href="https://github.com/micro/mu/blob/main/docs/SPECIALISTS.md">Agent and workflow documentation</a></div></section>`)
	b.WriteString(`<section class="record-card"><div class="section-card-head"><h2>Schedules</h2><a href="/agents?view=scheduled">Manage</a></div>
<p>Run an instruction once or on a recurring schedule. Manage Morning Brief, Evening Digest and your own scheduled tasks.</p><div class="form-actions"><a class="btn" href="/agents?view=scheduled&amp;new=1">New scheduled task</a></div>`)
	for _, item := range events.List(owner) {
		if item.Kind != "" || item.Prompt == "" || item.Builtin {
			continue
		}
		status := item.LocalTime().Format("Mon 2 Jan, 15:04 MST")
		if item.Paused {
			status = "Disabled"
		}
		b.WriteString(`<div class="list-row"><div class="grow"><a class="record-title" href="/agents?view=scheduled&amp;event=` + html.EscapeString(url.QueryEscape(item.ID)) + `">` + html.EscapeString(item.Title) + `</a><div class="text-muted text-sm">` + html.EscapeString(status) + `</div></div></div>`)
	}
	return b.String() + `</section></div>`
}
