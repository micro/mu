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

func workflowsHTML(owner, token string) string {
	var b strings.Builder
	b.WriteString(`<div class="page-stack"><section class="record-card section-stack"><div class="section-card-head"><h2>Workflows</h2><a class="btn" href="/studio?view=workflows&amp;mode=new">New workflow</a></div><p>Write instructions for an assistant. Run them now or on a schedule. Results arrive in Inbox.</p>`)
	own, templates, err := agent.ListWorkflows(owner)
	if err != nil {
		b.WriteString(`<p>Some workflow definitions are unavailable. Check which agents are installed.</p>`)
	}
	if len(own) == 0 {
		b.WriteString(`<p>No saved workflows yet. Create one or customize a template.</p>`)
	}
	for _, item := range own {
		b.WriteString(`<div class="list-row"><div class="grow"><a class="record-title" href="` + workflowLink(item.Ref) + `">` + html.EscapeString(item.Name) + `</a><p>` + html.EscapeString(item.Description) + `</p></div><a href="` + workflowLink(item.Ref) + `">Open</a></div>`)
	}
	b.WriteString(`</section><section class="record-card"><div class="section-card-head"><h2>Runs and schedules</h2><a href="/inbox">Inbox</a></div>`)
	count := 0
	for _, item := range events.List(owner) {
		if item.Kind != agent.WorkflowScheduleKind || item.WorkflowHidden {
			continue
		}
		count++
		status := item.LocalTime().Format("Mon 2 Jan, 15:04 MST")
		if item.Repeat != "" {
			status += " · " + item.Repeat
		}
		if item.Paused {
			status = "Paused"
		} else if item.Fired {
			status = "Dispatched"
		} else {
			status = "Next: " + status
		}
		switch item.WorkflowState {
		case "queued":
			if item.WorkflowStart.IsZero() && !item.Paused {
				status = "Queued · Result will arrive in Inbox"
			}
		case "running":
			status += " · Running"
		case "delivered":
			status += " · Result in Inbox"
		case "failed":
			status += " · Failed — see Inbox"
		case "delivery failed":
			status += " · Delivery failed"
		}
		if !item.WorkflowLastRun.IsZero() && item.Repeat != "" {
			status += " · Last run " + item.WorkflowLastRun.In(item.LocalTime().Location()).Format("Mon 2 Jan, 15:04 MST")
		}
		b.WriteString(`<div id="run-` + html.EscapeString(item.ID) + `" class="list-row" role="status" style="scroll-margin-top:6rem"><div class="grow"><strong>` + html.EscapeString(item.Title) + `</strong><div class="text-muted text-sm">` + html.EscapeString(status) + `</div></div>`)
		if !item.Paused && !item.Fired {
			b.WriteString(`<form method="post" action="` + workflowURL + `">` + app.CSRFField(token) + `<input type="hidden" name="id" value="` + html.EscapeString(item.ID) + `"><button type="submit" name="action" value="cancel">Cancel</button></form>`)
		} else if item.Paused || item.WorkflowState == "delivered" || item.WorkflowState == "failed" || item.WorkflowState == "delivery failed" {
			if item.WorkflowState != "running" {
				b.WriteString(`<form method="post" action="` + workflowURL + `">` + app.CSRFField(token) + `<input type="hidden" name="id" value="` + html.EscapeString(item.ID) + `"><button type="submit" name="action" value="dismiss">Dismiss</button></form>`)
			}
		}
		b.WriteString(`</div>`)
	}
	if count == 0 {
		b.WriteString(`<p>No workflow runs yet.</p>`)
	}
	b.WriteString(`</section><section class="record-card"><div class="section-card-head"><h2>Scheduled updates</h2><a href="/studio?view=workflows&amp;mode=updates">Manage</a></div><p>Manage Morning Brief, Evening Digest and other recurring updates.</p><a href="/studio?view=workflows&amp;mode=updates&amp;new=1">New update</a>`)
	for _, item := range events.List(owner) {
		if item.Kind != "" || item.Prompt == "" || item.Builtin {
			continue
		}
		status := item.LocalTime().Format("Mon 2 Jan, 15:04 MST")
		if item.Paused {
			status = "Disabled"
		}
		b.WriteString(`<div class="list-row"><div class="grow"><a class="record-title" href="/studio?view=workflows&amp;mode=updates&amp;event=` + html.EscapeString(url.QueryEscape(item.ID)) + `">` + html.EscapeString(item.Title) + `</a><div class="text-muted text-sm">` + html.EscapeString(status) + `</div></div></div>`)
	}
	b.WriteString(`</section><section class="record-card"><h2>Workflow templates</h2>`)
	if len(templates) == 0 && err == nil {
		b.WriteString(`<p>No workflow templates are installed. Optional definitions are available in <a href="https://github.com/micro/xyz">XYZ</a>.</p>`)
	}
	for _, item := range templates {
		calls := " agent calls"
		if len(item.Steps) == 1 {
			calls = " agent call"
		}
		b.WriteString(`<div class="list-row"><div class="grow"><a class="record-title" href="` + workflowLink(item.Ref) + `">` + html.EscapeString(item.Name) + `</a><p>` + html.EscapeString(item.Description) + `</p><div class="text-muted text-sm">` + strconv.Itoa(len(item.Steps)) + calls + `</div></div><a href="` + workflowLink(item.Ref) + `">Run</a></div>`)
	}
	return b.String() + `</section></div>`
}
