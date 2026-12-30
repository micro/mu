package work

import (
	"fmt"
	"html"
	"mu/agent"
	"mu/internal/api"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/group"
	"mu/service/events"
	"mu/service/tasks"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

// TasksHandler keeps the personal list and activity together without
// making the Tasks service depend on the agent runtime.
func TasksHandler(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if r.Method == http.MethodGet && !app.WantsJSON(r) && q.Get("id") == "" && q.Get("new") != "1" && q.Get("error") == "" {
		target := "/work"
		if q.Get("status") != "" {
			target += "?status=" + url.QueryEscape(q.Get("status"))
		}
		http.Redirect(w, r, target, http.StatusSeeOther)
		return
	}
	tasks.WorkspaceHandler(w, r, func(owner, id string) string {
		if id == "" {
			return agent.DefaultName()
		}
		return agent.NameOf(owner, id)
	}, views("tasks"))
}
func views(active string) string {
	return app.ViewNavigation("Work views", active, []app.ViewLink{{Key: "tasks", Label: "Tasks", URL: "/work"}, {Key: "scheduled", Label: "Scheduled", URL: "/work?view=scheduled"}, {Key: "history", Label: "History", URL: "/work?view=history"}}, false)
}

func finished(status string) bool {
	return status == tasks.StatusDone || status == tasks.StatusCanceled || status == tasks.StatusFailed
}
func Handler(w http.ResponseWriter, r *http.Request) {
	pathID, valid := api.ResourcePath(r.URL.Path, "/work")
	if !valid {
		app.NotFound(w, r, "Work not found")
		return
	}
	var ok bool
	r, ok = api.ResourceID(w, r, pathID)
	if !ok {
		return
	}

	if r.URL.Query().Has("group") {
		sharedPage(w, r)
		return
	}
	if app.WantsJSON(r) || app.SendsJSON(r) {
		r = api.CredentialRequest(r)
		if !api.AuthorizeProduct(w, r, "work", r.Method != "GET") {
			return
		}
		if r.Method == "POST" {
			api.JSONAction(w, r, "work", "submit")
			return
		}
		if r.Method == "GET" && r.URL.Query().Get("id") == "" && r.URL.Query().Get("build") == "" && r.URL.Query().Get("schedule") == "" {
			args := map[string]any{}
			if status := r.URL.Query().Get("status"); status != "" {
				args["status"] = status
			}
			api.RespondOperation(w, r, "work_list", args)
			return
		}
	}
	_, acc, err := auth.RequireSession(r)
	if err != nil {
		app.RedirectToLogin(w, r)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	scheduled := pathID == "" && r.URL.Query().Get("view") == "scheduled"
	if r.Method == http.MethodPost && !scheduled {
		r.Body = http.MaxBytesReader(w, r.Body, 65536)
		if r.ParseForm() != nil {
			app.BadRequest(w, r, "Invalid form")
			return
		}
		if r.PostForm.Get("timing") == "later" {
			if r.PostForm.Get("agent") != "" {
				app.BadRequest(w, r, "Only Micro can run scheduled tasks")
				return
			}
			r.Form.Set("action", "create-schedule")
			r.PostForm.Set("action", "create-schedule")
			scheduled = true
		}
	}
	if scheduled {
		if auth.TokenFromRequest(r) != nil || r.Header.Get("Authorization") != "" || r.Header.Get(api.TokenHeader) != "" {
			app.Forbidden(w, r, "Use a browser session to manage schedules.")
			return
		}
		agent.ScheduledUpdates(w, r, app.PageControls("", views("scheduled"), ""))
		return
	}
	if r.Method == http.MethodPost {
		workAction(w, r, acc.ID)
		return
	}
	if r.Method != http.MethodGet {
		app.MethodNotAllowed(w, r)
		return
	}
	auth.SetCSRFCookie(w, r)
	if id := r.URL.Query().Get("schedule"); id != "" {
		scheduleHistory(w, r, acc, id)
		return
	}
	if id := r.URL.Query().Get("build"); id != "" {
		for _, build := range buildsFor(acc.ID) {
			if build.ID == id {
				app.Respond(w, r, app.Response{Title: "App build", HTML: buildDetail(build), Data: build})
				return
			}
		}
		app.NotFound(w, r, "No app build with that ID")
		return
	}
	if id := r.URL.Query().Get("id"); id != "" {
		t, e := tasks.Get(acc.ID, id)
		if e != nil {
			app.NotFound(w, r, "No work with that ID")
			return
		}
		if r.URL.Query().Get("format") == "report" {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Content-Disposition", `attachment; filename="report.json"`)
			fmt.Fprint(w, diagnosticReport(t))
			return
		}
		if t.Occurrence != nil {
			if app.WantsJSON(r) {
				status, _ := occurrenceStatus(t, scheduleFor(t.Owner, t.Occurrence.Schedule))
				app.RespondJSON(w, map[string]any{"html": occurrenceDetail(t, auth.CSRFToken(r)), "status": status, "work": publicTask(t)})
				return
			}
			app.Respond(w, r, app.Response{Title: "Scheduled run", HTML: `<div id="work-detail" class="page-stack">` + occurrenceDetail(t, auth.CSRFToken(r)) + `</div>` + workPollJS})
			return
		}
		body := workDetail(t, auth.CSRFToken(r))
		if app.WantsJSON(r) {
			app.RespondJSON(w, map[string]any{"html": body, "status": t.Status, "work": publicTask(t)})
			return
		}
		app.Respond(w, r, app.Response{Title: "Work", HTML: `<div id="work-detail" class="page-stack">` + body + `</div>` + workPollJS})
		return
	}
	if r.URL.Query().Get("view") == "new" {
		body := agent.NewTaskForm(acc, auth.CSRFToken(r), false)
		app.Respond(w, r, app.Response{Title: "New task", HTML: app.EditorPage("/work", "Work", body)})
		return
	}
	filter := r.URL.Query().Get("status")
	archived := r.URL.Query().Get("view") == "archived" || filter == "archived"
	history := archived || finished(filter) || (filter == "" && r.URL.Query().Get("view") == "history")
	active, base := "tasks", "/work"
	actions := `<a class="link-button" href="/agents">Agents</a>` + app.ActionLink("/work?view=new", "New task")
	if history {
		active, base, actions = "history", "/work?view=history", ""
	}
	var b strings.Builder
	current := filter
	if archived {
		current = "archived"
	}
	choices := []app.ViewLink{{Key: "", Label: "All", URL: base}}
	for _, f := range []struct{ value, label string }{{"todo", "To do / queued"}, {"doing", "Running"}, {"blocked", "Needs input"}, {"failed", "Failed"}, {"done", "Done"}, {"canceled", "Stopped"}, {"archived", "Archived"}} {
		if (finished(f.value) || f.value == "archived") != history {
			continue
		}
		choices = append(choices, app.ViewLink{Key: f.value, Label: f.label, URL: "/work?status=" + f.value})
	}
	b.WriteString(app.PageControls("", views(active), app.FilteredActions("Work status", current, choices, actions)))
	matches := func(status string) bool { return finished(status) == history && (filter == "" || filter == status) }
	type entry struct {
		title, target, status, kind string
		created, updated            time.Time
	}
	var entries []entry
	groups, _, groupErr := group.List(acc.ID)
	if groupErr != nil {
		app.Error(w, r, 503, "Could not load groups.")
		return
	}
	b.WriteString(groupPicker(groups, ""))
	for _, g := range groups {
		if g.Encrypted || archived {
			continue
		}
		shared, e := tasks.WorkItems(group.Scope(g.ID), func(t *tasks.Task) bool {
			return t.AssignedBy != "" && (t.Member == acc.ID || t.AssignedBy == acc.ID) && matches(t.Status)
		})
		if e != nil {
			app.Error(w, r, 503, "Could not load shared work.")
			return
		}
		target := sharedURL(g.ID)
		if history {
			target += "&amp;view=history"
		}
		for _, t := range shared {
			entries = append(entries, entry{t.Title, target + "#task-" + url.QueryEscape(t.ID), t.Status, g.Name + " · " + sharedAssignee(t, acc.ID), t.Created, t.Updated})
		}
	}
	if !archived {
		for _, build := range buildsFor(acc.ID) {
			status := "doing"
			switch build.State {
			case "queued":
				status = "todo"
			case "canceled":
				status = "canceled"
			case "complete":
				status = "done"
			case "failed":
				status = "failed"
			}
			if !matches(status) {
				continue
			}
			title := []rune(build.Prompt)
			if len(title) > 100 {
				title = append(title[:100], '…')
			}
			entries = append(entries, entry{string(title), "/work?build=" + url.QueryEscape(build.ID), status, "App build", build.Created, build.Updated})
		}
	}
	schedules := map[string]*events.Event{}
	for _, e := range events.List(acc.ID) {
		schedules[e.ID] = e
	}
	statusOf := func(t *tasks.Task) (string, string) {
		if t.Occurrence != nil {
			return occurrenceStatus(t, schedules[t.Occurrence.Schedule])
		}
		return t.Status, ""
	}
	items, err := tasks.WorkItems(acc.ID, func(t *tasks.Task) bool {
		if t.Archived || archived {
			return t.Archived == archived
		}
		status, _ := statusOf(t)
		return matches(status)
	})
	if err != nil {
		app.Error(w, r, 503, "Could not load work.")
		return
	}
	for _, task := range items {
		status, label := statusOf(task)
		target := "/work?id=" + url.QueryEscape(task.ID)
		if task.Occurrence != nil {
			label = "Scheduled work · " + label
		} else {
			label = assignee(task)
			if task.Assignee == tasks.Me && !task.Archived {
				target = "/tasks?id=" + url.QueryEscape(task.ID)
			}
		}
		entries = append(entries, entry{task.Title, target, status, label, task.Created, task.Updated})
	}
	sort.SliceStable(entries, func(i, j int) bool {
		if history {
			return entries[i].updated.After(entries[j].updated)
		}
		return entries[i].created.After(entries[j].created)
	})
	pager := app.Paginate(r, len(entries), 25)
	for _, item := range entries[pager.From:pager.To] {
		statusHTML := badge(item.status)
		if id, personal := strings.CutPrefix(item.target, "/tasks?id="); personal && item.status == tasks.StatusTodo {
			raw, _ := url.QueryUnescape(id)
			statusHTML = `<form method="POST" action="/work" class="form-actions">` + app.CSRFField(auth.CSRFToken(r)) + `<input type="hidden" name="id" value="` + html.EscapeString(raw) + `"><input type="hidden" name="return" value="list"><span class="status-badge">To do</span><button name="action" value="done">Mark done</button></form>`
		}
		if strings.HasPrefix(item.kind, "Scheduled work ·") {
			statusHTML = ""
		}
		b.WriteString(`<article class="record-card"><a class="record-title" href="` + item.target + `">` + html.EscapeString(item.title) + `</a><div class="metadata-row">` + statusHTML + `<span>` + html.EscapeString(item.kind) + `</span><time datetime="` + item.created.Format(time.RFC3339) + `" title="` + item.created.Format(time.RFC1123) + `">Created ` + app.TimeAgo(item.created) + `</time><span>Updated ` + app.TimeAgo(item.updated) + `</span></div></article>`)
	}
	b.WriteString(pager.Nav("/work?status=" + url.QueryEscape(filter) + "&view=" + url.QueryEscape(r.URL.Query().Get("view"))))
	if len(entries) == 0 {
		if history {
			b.WriteString(`<p>No matching history.</p>`)
		} else if filter == "" {
			b.WriteString(`<p>No open tasks. Add something for yourself or ask an agent to do it.</p>`)
		} else {
			b.WriteString(`<p>No matching tasks.</p>`)
		}
	}
	app.Respond(w, r, app.Response{Title: "Work", HTML: `<div class="page-stack">` + b.String() + `</div>`})
}

func workAction(w http.ResponseWriter, r *http.Request, owner string) {
	if !auth.StrictCSRF(r) {
		app.Forbidden(w, r, "Invalid CSRF token")
		return
	}
	action, id := r.PostForm.Get("action"), r.PostForm.Get("id")
	var err error
	if id != "" {
		if _, err = tasks.Get(owner, id); err != nil {
			app.NotFound(w, r, "No work with that ID")
			return
		}
	}
	switch action {
	case "stop":
		err = tasks.Stop(owner, id)
	case "archive", "restore":
		err = tasks.ArchiveTask(owner, id, action == "archive")
	case "delete":
		err = tasks.Remove(owner, id)
		if err == nil {
			id = ""
		}
	case "edit":
		t, _ := tasks.Get(owner, id)
		prompt := strings.TrimSpace(r.PostForm.Get("prompt"))
		if t == nil || t.Status == tasks.StatusDoing || prompt == "" || len(prompt) > 8000 {
			err = fmt.Errorf("stop work before editing, and enter a goal of up to 8000 bytes")
		} else {
			_, err = tasks.Update(owner, id, prompt, "", "", "", "")
		}
	case "done":
		t, _ := tasks.Get(owner, id)
		if t == nil || t.Assignee != tasks.Me {
			err = fmt.Errorf("only tasks assigned to you can be marked done manually")
		} else {
			_, err = tasks.Update(owner, id, "", "", tasks.StatusDone, "", "")
		}
	case "retry":
		t, _ := tasks.Get(owner, id)
		if t == nil || (t.Status != tasks.StatusFailed && t.Status != tasks.StatusBlocked && t.Status != tasks.StatusCanceled) {
			err = fmt.Errorf("only failed, blocked or stopped work can be retried")
		} else if err = workCredits(owner); err == nil {
			err = tasks.Run(owner, id)
		}
	case "":
		prompt := strings.TrimSpace(r.PostForm.Get("prompt"))
		if prompt == "" || len(prompt) > 8000 {
			err = fmt.Errorf("enter a goal of up to 8000 bytes")
			break
		}
		if r.PostForm.Get("agent") == "me" {
			var t *tasks.Task
			t, err = tasks.Create(owner, prompt, "", tasks.Me, time.Time{})
			if t != nil {
				id = t.ID
			}
		} else {
			result, callErr := api.Call(r, "work_submit", map[string]any{"prompt": prompt, "agent": r.PostForm.Get("agent")})
			err = callErr
			if m, ok := result.(map[string]any); ok {
				id, _ = m["id"].(string)
			}
		}
	default:
		err = fmt.Errorf("unknown action")
	}
	if err != nil {
		if e, ok := err.(*api.Failure); ok {
			app.Error(w, r, e.Status, e.Message)
		} else {
			app.BadRequest(w, r, err.Error())
		}
		return
	}
	if action == "done" && r.PostForm.Get("return") == "list" {
		id = ""
	}
	dest := "/work"
	if id != "" {
		dest += "?id=" + url.QueryEscape(id)
	}
	http.Redirect(w, r, dest, http.StatusSeeOther)
}
func assignee(t *tasks.Task) string {
	if t.Assignee == tasks.Me {
		return "Me"
	}
	return agent.NameOf(t.Owner, t.Agent)
}
func badge(status string) string { return app.WorkBadge(status) }
func state(status string) string { return app.WorkState(status) }
func taskBadge(t *tasks.Task) string {
	if t.Assignee == tasks.Me && t.Status == tasks.StatusTodo {
		return `<span class="status-badge">To do</span>`
	}
	return badge(t.Status)
}
func workDetail(t *tasks.Task, csrf string) string {
	var b strings.Builder
	if t.Thread != "" {
		b.WriteString(`<div class="section-actions"><a href="/?session=` + url.QueryEscape(t.Thread) + `">Conversation</a></div>`)
	}
	b.WriteString(`<h2>` + html.EscapeString(t.Title) + `</h2><div class="metadata-row">` + taskBadge(t) + `<span>` + html.EscapeString(assignee(t)) + `</span><span>Updated ` + app.TimeAgo(t.Updated) + `</span></div>`)
	if t.Result != "" {
		b.WriteString(`<section><h3>Outcome</h3>` + app.RenderString(t.Result) + `</section>`)
	}
	if t.Status == tasks.StatusDoing {
		b.WriteString(`<p role="status">Running · last update ` + t.Updated.Format("15:04:05 UTC") + `</p>`)
	}
	b.WriteString(`<section><h3>Activity</h3>` + stepHTML(t.Steps) + `</section>`)
	form := func(action, label string) {
		b.WriteString(`<form class="form-action" method="POST" action="/work">` + app.CSRFField(csrf) + `<input type="hidden" name="id" value="` + html.EscapeString(t.ID) + `"><input type="hidden" name="action" value="` + action + `"><button>` + label + `</button></form>`)
	}
	b.WriteString(`<div class="form-actions">`)
	if t.Status == tasks.StatusDoing {
		form("stop", "Stop")
	} else {
		if t.Status == tasks.StatusFailed || t.Status == tasks.StatusBlocked || t.Status == tasks.StatusCanceled {
			form("retry", "Retry")
		}
		if t.Assignee == tasks.Me && t.Status != tasks.StatusDone {
			form("done", "Mark done")
		}
		if t.Archived {
			form("restore", "Restore")
		} else {
			form("archive", "Archive")
		}
	}
	b.WriteString(`</div>`)
	if t.Status != tasks.StatusDoing {
		b.WriteString(`<details><summary>Edit instructions</summary><form method="POST" action="/work" class="form">` + app.CSRFField(csrf) + `<input type="hidden" name="action" value="edit"><input type="hidden" name="id" value="` + html.EscapeString(t.ID) + `">` + app.Field{Name: "prompt", Label: "Goal", Value: t.Title, Rows: 4, Max: 8000, Required: true}.HTML() + `<button>Save</button></form></details>`)
		b.WriteString(`<details><summary>Delete work</summary><p>Deletes this record and its attempt history. Completed external actions remain.</p>`)
		form("delete", "Delete")
		b.WriteString(`</details>`)
	}
	if t.Status == tasks.StatusFailed || t.Status == tasks.StatusBlocked || t.Status == tasks.StatusCanceled {
		b.WriteString(`<p class="text-muted">Review completed actions before retrying; they may be repeated.</p>`)
	}
	for i, a := range t.Attempts {
		b.WriteString(`<details><summary>Attempt ` + fmt.Sprint(i+1) + ` · ` + state(a.Status) + ` · ` + a.Started.Format("02 Jan 15:04 UTC") + `</summary><p class="text-muted">Run ` + html.EscapeString(a.ID) + ` · Version ` + html.EscapeString(a.Version) + `</p>` + stepHTML(a.Steps))
		if a.Error != "" {
			b.WriteString(`<h3>Error</h3><pre>` + html.EscapeString(a.Error) + `</pre>`)
		}
		if a.Report != "" {
			b.WriteString(`<h3>Final report</h3><pre>` + html.EscapeString(a.Report) + `</pre>`)
		}
		b.WriteString(`</details>`)
	}
	b.WriteString(`<details><summary>Diagnostic report</summary><p class="text-muted">Work ID: ` + html.EscapeString(t.ID) + `. Review the report for private content before sharing.</p><textarea id="report" class="report" readonly aria-label="Diagnostic report">` + html.EscapeString(diagnosticReport(t)) + `</textarea><div class="form-actions"><button type="button" onclick="navigator.clipboard.writeText(document.getElementById('report').value).then(function(){this.textContent='Copied'}.bind(this))">Copy report</button><a href="/work?id=` + url.QueryEscape(t.ID) + `&format=report">Download report</a><a href="/contact#support">Contact support</a></div></details>`)
	return b.String()
}
func stepHTML(steps []tasks.Step) string {
	if len(steps) == 0 {
		return `<p class="text-muted">No tool calls recorded yet.</p>`
	}
	var b strings.Builder
	for _, s := range steps {
		status := s.Status
		if status == "" {
			status = "done"
			if !s.OK {
				status = "failed"
			}
		}
		b.WriteString(`<details class="activity-step"><summary>` + html.EscapeString(s.Tool) + ` ` + badge(status) + fmt.Sprintf(` <span class="text-muted">%.1fs</span>`, s.Seconds) + `</summary>`)
		if !s.Started.IsZero() {
			b.WriteString(`<p>` + s.Started.Format("15:04:05 UTC") + `</p>`)
		}
		if s.Args != "" {
			b.WriteString(`<h3>Input</h3><pre>` + html.EscapeString(s.Args) + `</pre>`)
		} else if s.Detail != "" {
			b.WriteString(`<p>` + html.EscapeString(s.Detail) + `</p>`)
		}
		if s.Output != "" {
			b.WriteString(`<h3>Result</h3><pre>` + html.EscapeString(s.Output) + `</pre>`)
		}
		if s.Error != "" && s.Error != s.Output {
			b.WriteString(`<h3>Error</h3><pre>` + html.EscapeString(s.Error) + `</pre>`)
		}
		b.WriteString(`</details>`)
	}
	return b.String()
}

const workPollJS = `<script>(function(){var root=document.getElementById('work-detail');var count=0;async function poll(){if(!root||!root.isConnected||++count>360)return;try{var r=await fetch(location.pathname+location.search,{headers:{Accept:'application/json'}});if(!r.ok)return;var d=await r.json();var rendered=!root.contains(document.activeElement)&&!root.querySelector('details[open]');if(rendered)root.innerHTML=d.html;if(rendered&&d.status!=='doing')return;}catch(e){}setTimeout(poll,3000);}setTimeout(poll,3000);})();</script>`
