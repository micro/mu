package studio

import (
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"mu/agent"
	"mu/internal/api"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/userdb"
	"mu/service/events"
)

const workflowURL = "/studio?view=workflows"

func workflowLink(ref string) string {
	return workflowURL + "&amp;workflow=" + html.EscapeString(url.QueryEscape(ref))
}

func workflowPage(w http.ResponseWriter, r *http.Request, acc *auth.Account) {
	w.Header().Set("Cache-Control", "private, no-store")
	if auth.TokenFromRequest(r) != nil || r.Header.Get("Authorization") != "" || r.Header.Get(api.TokenHeader) != "" {
		app.Forbidden(w, r, "Use a browser session to manage workflows.")
		return
	}
	if r.Method == http.MethodPost {
		r.Body = http.MaxBytesReader(w, r.Body, 96<<10)
		if r.ParseForm() != nil || !auth.StrictCSRF(r) {
			app.Forbidden(w, r, "Refresh Studio before submitting.")
			return
		}
		if auth.CheckPostRate(acc.ID) != nil {
			app.Error(w, r, 429, "Try again later.")
			return
		}
		workflowPost(w, r, acc)
		return
	}
	if r.Method != http.MethodGet {
		app.MethodNotAllowed(w, r)
		return
	}
	auth.SetCSRFCookie(w, r)
	ref := r.URL.Query().Get("workflow")
	mode := r.URL.Query().Get("mode")
	body := ""
	if mode == "new" {
		body = workflowEditor(r, acc.ID, agent.Workflow{})
	} else if ref != "" {
		def, err := agent.ReadWorkflow(acc.ID, ref)
		if err != nil {
			workflowError(w, r, err)
			return
		}
		if mode == "edit" {
			if def.Template {
				def.Ref = ""
				def.Name += " copy"
			}
			body = workflowEditor(r, acc.ID, def)
		} else {
			_, quote, err := agent.QuoteWorkflow(acc.ID, ref)
			if err != nil {
				if def.Template {
					workflowError(w, r, err)
					return
				}
				body = `<div class="record-card section-stack"><p>The workflow cannot run because one or more steps are unavailable.</p><a href="` + workflowLink(ref) + `&amp;mode=edit">Edit workflow</a></div>`
			} else {
				body = workflowRunForm(r, acc, def, quote)
			}
		}
	} else {
		body = workflowsHTML(acc.ID, auth.CSRFToken(r))
	}
	app.Respond(w, r, app.Response{Title: "Studio", BodyClass: "studio-page", HTML: app.PageControls("", tabs("workflows"), "") + body})
}

func workflowPost(w http.ResponseWriter, r *http.Request, acc *auth.Account) {
	post := r.PostForm
	ref := post.Get("workflow")
	switch post.Get("action") {
	case "save":
		def := agent.Workflow{Ref: ref, Name: strings.TrimSpace(post.Get("name")), Description: strings.TrimSpace(post.Get("description")), Example: strings.TrimSpace(post.Get("example"))}
		for i := 1; i <= 5; i++ {
			suffix := strconv.Itoa(i)
			instruction := strings.TrimSpace(post.Get("step" + suffix))
			if instruction == "" {
				continue
			}
			def.Steps = append(def.Steps, agent.WorkflowStep{Agent: post.Get("agent" + suffix), Instruction: instruction})
		}
		saved, err := agent.SaveWorkflow(acc.ID, def)
		if err != nil {
			workflowError(w, r, err)
			return
		}
		http.Redirect(w, r, workflowURL+"&workflow="+url.QueryEscape(saved.Ref), http.StatusSeeOther)
	case "delete":
		if err := agent.DeleteWorkflow(acc.ID, ref); err != nil {
			workflowError(w, r, err)
			return
		}
		http.Redirect(w, r, workflowURL, http.StatusSeeOther)
	case "run", "schedule":
		credits, err := strconv.Atoi(post.Get("credits"))
		calls, err2 := strconv.Atoi(post.Get("calls"))
		if err != nil || err2 != nil {
			app.BadRequest(w, r, "Invalid workflow quote.")
			return
		}
		zone := workflowZone(acc)
		loc, _ := time.LoadLocation(zone)
		var when time.Time
		repeat := ""
		if post.Get("action") == "schedule" {
			when, err = time.ParseInLocation("2006-01-02T15:04", post.Get("when"), loc)
			if err != nil {
				app.BadRequest(w, r, "Choose a date and time.")
				return
			}
			repeat = post.Get("repeat")
		}
		queued, err := agent.QueueWorkflow(acc.ID, ref, post.Get("input"), post.Get("key"), agent.WorkflowQuote{Revision: post.Get("revision"), Calls: calls, Credits: credits}, when, repeat, zone)
		if err != nil {
			workflowError(w, r, err)
			return
		}
		http.Redirect(w, r, workflowURL+"#run-"+url.PathEscape(queued.ID), http.StatusSeeOther)
	case "cancel", "dismiss":
		id := post.Get("id")
		err := events.EditOwned(acc.ID, func(records map[string]*events.Event) error {
			e := records[id]
			if e == nil || e.Kind != agent.WorkflowScheduleKind {
				return userdb.ErrNotFound
			}
			if post.Get("action") == "dismiss" {
				if e.WorkflowState == "running" || (!e.Paused && (!e.Fired || (e.WorkflowState != "delivered" && e.WorkflowState != "failed" && e.WorkflowState != "delivery failed"))) {
					return errors.New("The workflow is still active.")
				}
				// Retain the idempotency key until normal fired-event retention.
				e.WorkflowHidden = true
				e.Paused = true
				e.Fired = true
				e.FiredAt = time.Now().UTC()
			} else {
				e.Paused = true
			}
			return nil
		})
		if err != nil {
			workflowError(w, r, err)
			return
		}
		http.Redirect(w, r, workflowURL, http.StatusSeeOther)
	default:
		app.BadRequest(w, r, "Unknown workflow action.")
	}
}

func workflowError(w http.ResponseWriter, r *http.Request, err error) {
	var pathErr *os.PathError
	switch {
	case errors.As(err, &pathErr):
		app.Log("workflow", "storage: %v", err)
		app.Error(w, r, 500, "Workflow storage is unavailable. Try again later.")
	case errors.Is(err, userdb.ErrForbidden), errors.Is(err, userdb.ErrNotFound):
		app.NotFound(w, r, "Workflow not found.")
	default:
		app.Error(w, r, 400, err.Error())
	}
}

func workflowZone(acc *auth.Account) string {
	if acc.Zone != "" && acc.Zone != "Local" {
		if _, err := time.LoadLocation(acc.Zone); err == nil {
			return acc.Zone
		}
	}
	return "UTC"
}

func workflowEditor(r *http.Request, owner string, def agent.Workflow) string {
	agents, err := agent.WorkflowAgents(owner)
	if err != nil {
		return app.EditorPage(workflowURL, "Workflows", `<p>Agents are unavailable. Check the server configuration.</p>`)
	}
	title := "New workflow"
	if def.Ref != "" {
		title = "Edit workflow"
	}
	var b strings.Builder
	b.WriteString(`<h2>` + title + `</h2><p>Each step receives the original input and the previous step’s result. Choose Micro, installed agents or your agents with an explicit public-only service scope. Workflows use supplied text and public tools, never your private inbox or calendar.</p><form class="form record-editor" method="post" action="` + workflowURL + `">` + app.CSRFField(auth.CSRFToken(r)) +
		`<input type="hidden" name="action" value="save"><input type="hidden" name="workflow" value="` + html.EscapeString(def.Ref) + `">
<label for="workflow-name">Name</label><input id="workflow-name" name="name" maxlength="100" required value="` + html.EscapeString(def.Name) + `">
<label for="workflow-description">Description</label><input id="workflow-description" name="description" maxlength="400" value="` + html.EscapeString(def.Description) + `">
<label for="workflow-example">Default input (optional)</label><textarea name="example" id="workflow-example" maxlength="12000" rows="3">` + html.EscapeString(def.Example) + `</textarea><h3>Steps</h3>`)
	for i := 0; i < 5; i++ {
		step := agent.WorkflowStep{}
		if i < len(def.Steps) {
			step = def.Steps[i]
		}
		n := strconv.Itoa(i + 1)
		optional := i > 0 && i >= len(def.Steps)
		if optional {
			b.WriteString(`<details><summary>Add step ` + n + `</summary>`)
		}
		b.WriteString(`<fieldset class="section-stack"><legend>Step ` + n + `</legend><label for="workflow-agent-` + n + `">Agent</label><select id="workflow-agent-` + n + `" name="agent` + n + `">`)
		found := step.Agent == ""
		for _, a := range agents {
			sel := ""
			if a.ID == step.Agent {
				sel = " selected"
				found = true
			}
			b.WriteString(`<option value="` + html.EscapeString(a.ID) + `"` + sel + `>` + html.EscapeString(a.Name) + `</option>`)
		}
		if !found {
			b.WriteString(`<option value="` + html.EscapeString(step.Agent) + `" selected>Unavailable agent</option>`)
		}
		b.WriteString(`</select><label for="workflow-step-` + n + `">Instruction</label><textarea id="workflow-step-` + n + `" name="step` + n + `" maxlength="2000" rows="3"`)
		if i == 0 {
			b.WriteString(" required")
		}
		b.WriteString(`>` + html.EscapeString(step.Instruction) + `</textarea></fieldset>`)
		if optional {
			b.WriteString(`</details>`)
		}
	}
	b.WriteString(`<div class="form-actions"><button type="submit">Save workflow</button><a href="` + workflowURL + `">Cancel</a></div></form>`)
	return app.EditorPage(workflowURL, "Workflows", b.String())
}

func workflowRunForm(r *http.Request, acc *auth.Account, w agent.Workflow, q agent.WorkflowQuote) string {
	var b strings.Builder
	b.WriteString(`<div class="page-stack"><section class="record-card section-stack"><div class="section-card-head"><h2>` + html.EscapeString(w.Name) + `</h2><a href="` + workflowLink(w.Ref) + `&amp;mode=edit">`)
	if w.Template {
		b.WriteString("Customize")
	} else {
		b.WriteString("Edit")
	}
	b.WriteString(`</a></div><p>` + html.EscapeString(w.Description) + `</p><ol>`)
	agents, _ := agent.WorkflowAgents(acc.ID)
	names := map[string]string{}
	for _, a := range agents {
		names[a.ID] = a.Name
	}
	for _, s := range w.Steps {
		b.WriteString(`<li><strong>` + html.EscapeString(names[s.Agent]) + `</strong> — ` + html.EscapeString(s.Instruction) + `</li>`)
	}
	b.WriteString(`</ol><p>Your result will arrive in Inbox. You can leave this page while it runs. Input and results may reach your configured model. Agents do not access private services in this workflow runner.</p><form class="form record-editor" method="post" action="` + workflowURL + `">` + app.CSRFField(auth.CSRFToken(r)) +
		`<input type="hidden" name="workflow" value="` + html.EscapeString(w.Ref) + `"><input type="hidden" name="key" value="` + uuid.NewString() + `"><input type="hidden" name="revision" value="` + html.EscapeString(q.Revision) + `"><input type="hidden" name="calls" value="` + strconv.Itoa(q.Calls) + `"><input type="hidden" name="credits" value="` + strconv.Itoa(q.Credits) + `">
<label for="workflow-input">Input</label><textarea id="workflow-input" name="input" rows="6" maxlength="12000" required>` + html.EscapeString(w.Example) + `</textarea>`)
	fmt.Fprintf(&b, `<p>%d agent steps · %d standard credits per run. Public service calls may incur additional credits. Runs stop on a failed step.</p>`, q.Calls, q.Credits)
	b.WriteString(`<div class="form-actions"><button type="submit" name="action" value="run">Run now</button></div><details><summary>Schedule workflow</summary><div class="section-stack"><label for="workflow-time">Start date and time (` + html.EscapeString(workflowZone(acc)) + `)</label><input type="datetime-local" id="workflow-time" name="when"><label for="workflow-repeat">Repeat</label><select id="workflow-repeat" name="repeat"><option value="">Once</option><option value="daily">Daily</option><option value="weekdays">Weekdays</option><option value="weekly">Weekly</option></select><p>Each occurrence uses the same input and quote. If the workflow or standard price changes, the run stops instead of accepting new terms.</p><button type="submit" name="action" value="schedule">Schedule</button></div></details></form></section>`)
	if !w.Template {
		b.WriteString(`<section class="record-card"><form class="form-actions" method="post" action="` + workflowURL + `">` + app.CSRFField(auth.CSRFToken(r)) + `<input type="hidden" name="workflow" value="` + html.EscapeString(w.Ref) + `"><p>Deleting this workflow cancels future runs.</p><button type="submit" name="action" value="delete">Delete workflow</button></form></section>`)
	}
	return b.String() + `</div>`
}
