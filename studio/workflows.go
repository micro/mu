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
	"unicode/utf8"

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
	if r.URL.Query().Get("mode") == "updates" {
		if r.Method == http.MethodGet {
			q := r.URL.Query()
			q.Del("mode")
			q.Set("view", "scheduled")
			http.Redirect(w, r, "/work?"+q.Encode(), http.StatusSeeOther)
			return
		}
		agent.ScheduledUpdates(w, r, app.PageControls("", tabs("workflows"), ""))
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
		body = workflowsHTML(acc.ID)
	}
	app.Respond(w, r, app.Response{Title: "Studio", BodyClass: "studio-page", HTML: app.PageControls("", tabs("workflows"), "") + body})
}

func workflowPost(w http.ResponseWriter, r *http.Request, acc *auth.Account) {
	post := r.PostForm
	ref := post.Get("workflow")
	switch post.Get("action") {
	case "save":
		var def agent.Workflow
		if post.Has("document") {
			if ref != "" {
				existing, err := agent.ReadWorkflow(acc.ID, ref)
				if err != nil {
					workflowError(w, r, err)
					return
				}
				def = existing
				if def.Template {
					def.Ref = ""
				}
			}
			if err := applyDocument(&def, post.Get("document"), post.Get("assistant")); err != nil {
				workflowError(w, r, err)
				return
			}
		} else {
			// Allow forms opened before the deployment to finish saving.
			def = agent.Workflow{Ref: ref, Name: strings.TrimSpace(post.Get("name")), Description: strings.TrimSpace(post.Get("description")), Example: strings.TrimSpace(post.Get("example"))}
			for i := 1; i <= 5; i++ {
				suffix := strconv.Itoa(i)
				instruction := strings.TrimSpace(post.Get("step" + suffix))
				if instruction == "" {
					continue
				}
				def.Steps = append(def.Steps, agent.WorkflowStep{Agent: post.Get("agent" + suffix), Instruction: instruction})
			}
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
		input := post.Get("input")
		if strings.TrimSpace(input) == "" {
			input = "Follow the workflow instructions as written."
		}
		queued, err := agent.QueueWorkflow(acc.ID, ref, input, post.Get("key"), agent.WorkflowQuote{Revision: post.Get("revision"), Calls: calls, Credits: credits}, when, repeat, zone)
		if err != nil {
			workflowError(w, r, err)
			return
		}
		http.Redirect(w, r, "/work?view=scheduled#run-"+url.PathEscape(queued.ID), http.StatusSeeOther)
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
		http.Redirect(w, r, "/work?view=scheduled", http.StatusSeeOther)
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

// The title and instructions travel together. Keep existing multi-agent
// boundaries explicit so a pasted Markdown heading never adds a model call.
func workflowDocument(w agent.Workflow) string {
	if w.Name == "" && len(w.Steps) == 0 {
		return ""
	}
	var parts []string
	for _, step := range w.Steps {
		parts = append(parts, step.Instruction)
	}
	return "# " + w.Name + "\n\n" + strings.Join(parts, workflowDivider)
}

const workflowDivider = "\n\n<!-- next assistant -->\n\n"

func applyDocument(w *agent.Workflow, raw, assistant string) error {
	doc := strings.TrimSpace(strings.ReplaceAll(raw, "\r\n", "\n"))
	if doc == "" {
		return errors.New("Write instructions for your agent.")
	}
	first, rest, _ := strings.Cut(doc, "\n")
	if strings.HasPrefix(first, "# ") {
		w.Name = strings.TrimSpace(first[2:])
		doc = strings.TrimSpace(rest)
	} else {
		w.Name = first
		for len(w.Name) > 100 {
			_, size := utf8.DecodeLastRuneInString(w.Name)
			w.Name = w.Name[:len(w.Name)-size]
		}
	}
	if w.Name == "" || len(w.Name) > 100 || doc == "" {
		return errors.New("Use a short title and add instructions below it.")
	}
	if len(w.Steps) <= 1 {
		if assistant == "" {
			assistant = "micro-text"
			if len(w.Steps) == 1 {
				assistant = w.Steps[0].Agent
			}
		}
		w.Steps = []agent.WorkflowStep{{Agent: assistant, Instruction: doc}}
		return nil
	}
	parts := strings.Split(doc, workflowDivider)
	if len(parts) != len(w.Steps) {
		return errors.New("Keep each agent divider on its own line with a blank line before and after.")
	}
	for i := range parts {
		w.Steps[i].Instruction = strings.TrimSpace(parts[i])
	}
	return nil
}

func workflowEditor(r *http.Request, owner string, def agent.Workflow) string {
	title := "New workflow"
	if def.Ref != "" && !def.Template {
		title = "Edit workflow"
	}
	var b strings.Builder
	b.WriteString(`<h2>` + title + `</h2><p>Describe what you want done in Markdown. Start with a # heading for the title. After saving, run it once or set a schedule.</p><form class="form record-editor" method="post" action="` + workflowURL + `">` + app.CSRFField(auth.CSRFToken(r)) +
		`<input type="hidden" name="action" value="save"><input type="hidden" name="workflow" value="` + html.EscapeString(def.Ref) + `">`)
	agents, err := agent.WorkflowAgents(owner)
	if err != nil {
		return app.EditorPage(workflowURL, "Workflows", "<p>Agents are unavailable.</p>")
	}
	if len(def.Steps) > 1 {
		names := map[string]string{}
		for _, a := range agents {
			names[a.ID] = a.Name
		}
		b.WriteString(`<p>Keep the dividers between agents. They run in this order.</p><ol>`)
		for _, step := range def.Steps {
			b.WriteString("<li>" + html.EscapeString(names[step.Agent]) + "</li>")
		}
		b.WriteString("</ol>")
	}
	b.WriteString(`<label for="workflow-document">Instructions</label><textarea id="workflow-document" name="document" rows="14" required placeholder="# Arabic practice&#10;&#10;Teach me three words about travel.&#10;Give an example sentence for each.&#10;Finish with a short quiz.">` + html.EscapeString(workflowDocument(def)) + `</textarea>`)
	if len(def.Steps) <= 1 {
		selected := "micro-text"
		if len(def.Steps) == 1 {
			selected = def.Steps[0].Agent
		}
		b.WriteString(`<label for="assistant">Agent</label><select id="assistant" name="assistant">`)
		found := false
		for _, group := range []string{"Default", "My agents", "Templates"} {
			opened := false
			for _, a := range agents {
				kind := "Templates"
				if a.ID == "micro-text" {
					kind = "Default"
				} else if strings.HasPrefix(a.ID, "owned/") {
					kind = "My agents"
				}
				if kind != group {
					continue
				}
				if !opened {
					b.WriteString(`<optgroup label="` + group + `">`)
					opened = true
				}
				attr := ""
				if selected == a.ID {
					attr, found = " selected", true
				}
				name := a.Name
				if kind == "My agents" {
					name = strings.TrimSuffix(name, " (your agent)")
				}
				b.WriteString(`<option value="` + html.EscapeString(a.ID) + `"` + attr + `>` + html.EscapeString(name) + `</option>`)
			}
			if opened {
				b.WriteString("</optgroup>")
			}
		}
		if !found {
			b.WriteString(`<option selected value="` + html.EscapeString(selected) + `">Unavailable agent</option>`)
		}
		b.WriteString("</select>")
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
	b.WriteString(`</a></div><p>` + html.EscapeString(w.Description) + `</p>`)
	agents, _ := agent.WorkflowAgents(acc.ID)
	names := map[string]string{}
	for _, a := range agents {
		names[a.ID] = a.Name
	}
	for _, s := range w.Steps {
		b.WriteString(`<h3>` + html.EscapeString(names[s.Agent]) + `</h3><div class="markdown">` + string(app.RenderNoImages([]byte(s.Instruction))) + `</div>`)
	}
	b.WriteString(`<p>Your result will arrive in Inbox. You can leave this page while it runs. Input and results may reach your configured model. Agents do not access private services in this workflow runner.</p><form class="form record-editor" method="post" action="` + workflowURL + `">` + app.CSRFField(auth.CSRFToken(r)) +
		`<input type="hidden" name="workflow" value="` + html.EscapeString(w.Ref) + `"><input type="hidden" name="key" value="` + uuid.NewString() + `"><input type="hidden" name="revision" value="` + html.EscapeString(q.Revision) + `"><input type="hidden" name="calls" value="` + strconv.Itoa(q.Calls) + `"><input type="hidden" name="credits" value="` + strconv.Itoa(q.Credits) + `">
<label for="workflow-input">Additional input (optional)</label><textarea id="workflow-input" name="input" rows="3" maxlength="12000">` + html.EscapeString(w.Example) + `</textarea>`)
	fmt.Fprintf(&b, `<p>%d credits per run. Public services may cost extra.</p>`, q.Credits)
	b.WriteString(`<div class="form-actions"><button type="submit" name="action" value="run">Run now</button></div><details><summary>Schedule workflow</summary><div class="section-stack"><label for="workflow-time">Start date and time (` + html.EscapeString(workflowZone(acc)) + `)</label><input type="datetime-local" id="workflow-time" name="when"><label for="workflow-repeat">Repeat</label><select id="workflow-repeat" name="repeat"><option value="">Once</option><option value="daily">Daily</option><option value="weekdays">Weekdays</option><option value="weekly">Weekly</option></select><p>Each occurrence uses the same input and quote. If the workflow or standard price changes, the run stops instead of accepting new terms.</p><button type="submit" name="action" value="schedule">Schedule</button></div></details></form></section>`)
	if !w.Template {
		b.WriteString(`<section class="record-card"><form class="form-actions" method="post" action="` + workflowURL + `">` + app.CSRFField(auth.CSRFToken(r)) + `<input type="hidden" name="workflow" value="` + html.EscapeString(w.Ref) + `"><p>Deleting this workflow cancels future runs.</p><button type="submit" name="action" value="delete">Delete workflow</button></form></section>`)
	}
	return b.String() + `</div>`
}
