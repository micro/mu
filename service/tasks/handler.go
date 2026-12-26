package tasks

// The list, for the person whose list it is.
//
// Everything the tools do, the page does — add, hand to the agent, run, finish,
// remove — through the same functions, so the two cannot drift. The page is
// also where the agent's work comes back: a result written by a run at 6am is
// still on the task at lunchtime, which is the difference between an agent that
// answers and an agent that reports.

import (
	"fmt"
	"html"
	"net/http"
	neturl "net/url"
	"strings"

	"mu/internal/app"
	"mu/internal/auth"
)

// Handler serves /tasks.
func Handler(w http.ResponseWriter, r *http.Request) {
	NamedHandler(w, r, nil)
}

// NamedHandler receives the agent display-name resolver from the server.
func NamedHandler(w http.ResponseWriter, r *http.Request, name func(string, string) string) {
	WorkspaceHandler(w, r, name, "")
}

// WorkspaceHandler accepts navigation supplied by the host composition.
func WorkspaceHandler(w http.ResponseWriter, r *http.Request, name func(string, string) string, nav string) {
	if r.Method == http.MethodPost {
		rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/tasks"), "/")
		id, action, _ := strings.Cut(rest, "/")
		handleAction(w, r, id, action)
		return
	}
	if app.WantsJSON(r) {
		handleJSON(w, r)
		return
	}
	listPageWithNav(w, r, nav, name)
}

func handleJSON(w http.ResponseWriter, r *http.Request) {
	sess, _, err := auth.RequireSession(r)
	if err != nil {
		app.Unauthorized(w, r)
		return
	}
	app.RespondJSON(w, map[string]any{
		"tasks": List(sess.Account, strings.TrimSpace(r.URL.Query().Get("status"))),
	})
}

// handleAction adds, advances, runs or removes a task and returns to the page.
func handleAction(w http.ResponseWriter, r *http.Request, id, action string) {
	sess, _, err := auth.RequireSession(r)
	if err != nil {
		app.RedirectToLogin(w, r)
		return
	}
	if !auth.ValidCSRF(r) {
		app.Forbidden(w, r, "Invalid CSRF token")
		return
	}

	var actErr error
	switch {
	case id == "":
		due, err := ParseDue(strings.TrimSpace(r.FormValue("due")))
		if err != nil {
			actErr = err
			break
		}
		assignee := Me
		if r.FormValue("assign") == "agent" {
			assignee = Agent
		}
		_, actErr = Create(sess.Account, r.FormValue("title"), r.FormValue("detail"), assignee, due)

	default:
		actErr = ApplyAction(sess.Account, id, action)
	}

	dest := "/tasks"
	if actErr != nil {
		dest += "?error=" + neturl.QueryEscape(actErr.Error())
	}
	http.Redirect(w, r, dest, http.StatusSeeOther)
}

func listPageWithNav(w http.ResponseWriter, r *http.Request, nav string, names ...func(string, string) string) {
	sess, _, err := auth.RequireSession(r)
	if err != nil {
		app.RedirectToLogin(w, r)
		return
	}

	auth.SetCSRFCookie(w, r)
	csrf := auth.CSRFToken(r)
	filter := strings.TrimSpace(r.URL.Query().Get("status"))
	list := List(sess.Account, filter)
	if id := r.URL.Query().Get("id"); id != "" {
		for _, t := range List(sess.Account, "") {
			if t.ID != id {
				continue
			}
			label := ""
			if len(names) > 0 && names[0] != nil {
				label = names[0](t.Owner, t.Agent)
			}
			body := `<div class="section-actions"><a href="/tasks">All tasks</a></div>` + taskRow(t, csrf, label)
			if Running(t) {
				body += taskPollJS
			}
			app.Respond(w, r, app.Response{Title: t.Title, HTML: body})
			return
		}
		app.NotFound(w, r, "Task not found")
		return
	}

	if r.URL.Query().Get("new") == "1" {
		app.Respond(w, r, app.Response{Title: "New task", HTML: app.EditorPage("/tasks", "All tasks", addForm(csrf))})
		return
	}
	var b strings.Builder
	if msg := r.URL.Query().Get("error"); msg != "" {
		b.WriteString(app.Problem(msg))
	}
	b.WriteString(nav)

	// Filters. Counted, because "3 open" is the thing you want to know before
	// you decide whether to look.
	all := List(sess.Account, "")
	open, doing, failed, blocked := 0, 0, 0, 0
	for _, t := range all {
		if t.Status == StatusTodo {
			open++
		}
		if t.Status == StatusDoing {
			doing++
		}
		if t.Status == StatusFailed {
			failed++
		}
		if t.Status == StatusBlocked {
			blocked++
		}
	}
	b.WriteString(app.FilteredActions("Task status", filter, []app.ViewLink{
		{Key: "", Label: fmt.Sprintf("All (%d)", len(all)), URL: "/tasks"},
		{Key: StatusTodo, Label: fmt.Sprintf("To do (%d)", open), URL: "/tasks?status=" + StatusTodo},
		{Key: StatusDoing, Label: fmt.Sprintf("Running (%d)", doing), URL: "/tasks?status=" + StatusDoing},
		{Key: StatusFailed, Label: fmt.Sprintf("Failed (%d)", failed), URL: "/tasks?status=" + StatusFailed},
		{Key: StatusBlocked, Label: fmt.Sprintf("Needs input (%d)", blocked), URL: "/tasks?status=" + StatusBlocked},
		{Key: StatusDone, Label: "Done", URL: "/tasks?status=" + StatusDone},
	}, app.ActionLink("/tasks?new=1", "New task")))
	b.WriteString(`<div class="page-stack">`)
	if len(list) == 0 {
		b.WriteString(`<p class="text-sm text-muted">Nothing here yet. Add something you want to do, or ask your agent to help.</p>`)
	}

	running := 0
	for _, t := range list {
		if Running(t) {
			running++
		}
		label := ""
		if len(names) > 0 && names[0] != nil {
			label = names[0](t.Owner, t.Agent)
		}
		meta := t.Status
		if label != "" {
			meta += " · " + label
		}
		if !t.Due.IsZero() {
			meta += " · due " + t.Due.Format("2 Jan 15:04")
		}
		fmt.Fprintf(&b, `<a class="collection-item" href="/tasks?id=%s" data-task-id="%s" data-task-status="%s"><span class="collection-title">%s</span><span class="collection-preview">%s</span><span class="collection-when">%s</span></a>`, neturl.QueryEscape(t.ID), html.EscapeString(t.ID), html.EscapeString(t.Status), html.EscapeString(t.Title), html.EscapeString(meta), html.EscapeString(app.TimeAgo(t.Updated)))
	}
	b.WriteString(`</div>`)

	// A run takes seconds to a minute and the page was static, so the only way
	// to find out it had finished was to reload and guess. While anything is
	// with the agent, watch for it to land and refresh once it does — polling
	// the list this page already serves as JSON rather than reloading on a
	// timer, so nothing is thrown away mid-typing.
	if running > 0 {
		b.WriteString(taskPollJS)
	}
	title := "Tasks"
	if nav != "" {
		title = "Work"
	}
	app.Respond(w, r, app.Response{Title: title, HTML: b.String()})
}

func taskRow(t *Task, csrf string, labels ...string) string {
	label := "Agent"
	if len(labels) > 0 && strings.TrimSpace(labels[0]) != "" {
		label = labels[0]
	}
	return taskCard(t, csrf, label, func(action string) string { return "/tasks/" + neturl.PathEscape(t.ID) + "/" + action })
}

// DetailHTML reuses the task controls and result renderer inside a composing page.
func DetailHTML(t *Task, csrf, label string, actionURL func(string) string) string {
	body := taskCard(t, csrf, label, actionURL)
	if Running(t) {
		body += taskPollJS
	}
	return body
}

func taskCard(t *Task, csrf, label string, actionURL func(string) string) string {
	var b strings.Builder
	class := "task card"
	if !t.Open() {
		class += " task-done"
	}
	fmt.Fprintf(&b, `<div class="%s" id="task-%s" data-task-id="%s" data-task-status="%s">`, class, html.EscapeString(t.ID), html.EscapeString(t.ID), html.EscapeString(t.Status))

	fmt.Fprintf(&b, `<div class="task-title">%s</div>`, html.EscapeString(t.Title))

	var meta []string
	meta = append(meta, html.EscapeString(t.Status))
	if t.Assignee == Agent {
		meta = append(meta, html.EscapeString(label))
	}
	if !t.Due.IsZero() {
		meta = append(meta, "due "+html.EscapeString(t.Due.Local().Format("2 Jan 15:04")))
	}
	if t.Delivery != nil {
		meta = append(meta, "result delivery pending")
	}
	if Running(t) {
		meta = append(meta, `<span class="task-running">working…</span>`)
	}
	fmt.Fprintf(&b, `<div class="task-meta">%s</div>`, strings.Join(meta, " · "))

	if t.Detail != "" {
		if t.Thread != "" {
			b.WriteString(`<details class="task-context"><summary>Conversation context</summary>`)
		}
		render := app.Render
		if t.Thread != "" {
			render = app.RenderNoImages
		}
		fmt.Fprintf(&b, `<div class="task-detail">%s</div>`, render([]byte(t.Detail)))
		if t.Thread != "" {
			b.WriteString(`</details>`)
		}
	}
	// What the agent did, before what it concluded. A paragraph on its own
	// gives no way to tell research from invention; a list of the tools it ran
	// does, and it is the first thing to look at when an answer seems wrong.
	if len(t.Steps) > 0 {
		b.WriteString(`<details class="task-steps"><summary>` +
			fmt.Sprintf("%d step%s", len(t.Steps), plural(len(t.Steps))) + `</summary><ol>`)
		for _, st := range t.Steps {
			cls := "task-step"
			if !st.OK {
				cls += " failed"
			}
			line := html.EscapeString(st.Tool)
			if st.Detail != "" {
				line += ` <span class="task-step-detail">` + html.EscapeString(st.Detail) + `</span>`
			}
			fmt.Fprintf(&b, `<li class="%s">%s <span class="task-step-took">%.1fs</span></li>`,
				cls, line, st.Seconds)
		}
		b.WriteString(`</ol></details>`)
	}

	if t.Result != "" {
		// The agent's answer, kept where the work was asked for, and rendered:
		// a model writes markdown, and a list of findings shown as raw asterisks
		// and hashes reads as a bug in the thing that produced it.
		//
		// app.Render, not RenderTrusted — this text came out of a model that had
		// just read news articles and web pages, so any HTML in it is HTML
		// somebody else wrote.
		fmt.Fprintf(&b, `<div class="task-result">%s</div>`, app.Render([]byte(t.Outcome())))
	}

	b.WriteString(`<div class="form-actions">`)
	if t.Open() {
		button(&b, actionURL, "done", csrf, "Done", "")
		if t.Assignee == Agent {
			if !Running(t) && t.Delivery == nil {
				runLabel := "Run now"
				if t.Status == StatusFailed || t.Status == StatusBlocked {
					runLabel = "Retry"
				}
				button(&b, actionURL, "run", csrf, runLabel, "")
			}
			button(&b, actionURL, "unassign", csrf, "Take back", "")
		} else {
			button(&b, actionURL, "assign", csrf, "Give to agent", "")
		}
	} else {
		button(&b, actionURL, "reopen", csrf, "Reopen", "")
	}
	fmt.Fprintf(&b, `<form class="form-action" method="POST" action="%s" onsubmit="return confirm('Delete %s?')">
  <input type="hidden" name="action" value="delete">
  <input type="hidden" name="_csrf" value="%s">
  <button type="submit" class="btn btn-danger">Delete</button>
</form>`, html.EscapeString(actionURL("delete")),
		html.EscapeString(strings.ReplaceAll(t.Title, "'", "\\'")), html.EscapeString(csrf))
	b.WriteString(`</div></div>`)
	return b.String()
}

func button(b *strings.Builder, actionURL func(string) string, action, csrf, label, extra string) {
	fmt.Fprintf(b, `<form class="form-action" method="POST" action="%s">
  <input type="hidden" name="action" value="%s">
  <input type="hidden" name="_csrf" value="%s">%s
  <button type="submit" class="btn btn-quiet">%s</button>
</form>`, html.EscapeString(actionURL(action)), html.EscapeString(action), html.EscapeString(csrf), extra, html.EscapeString(label))
}

// taskPollJS reloads the page when the agent finishes something.
const taskPollJS = `<script>
(function(){
  var tries = 0;
  var watched = Array.from(document.querySelectorAll('[data-task-status="doing"]')).map(function(el){return el.dataset.taskId;});
  function check(){
    if (++tries > 120) return; // ten minutes, then stop asking
    fetch('/tasks', {headers:{'Accept':'application/json'}, credentials:'same-origin'})
      .then(function(r){ return r.json(); })
      .then(function(d){
        var changed = watched.some(function(id){return !(d.tasks||[]).some(function(t){return t.id===id && t.status==='doing';});});
        if (changed) { location.reload(); return; }
        setTimeout(check, 3000);
      })
      .catch(function(){ setTimeout(check, 5000); });
  }
  setTimeout(check, 3000);
})();
</script>`

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// addForm is the "what needs doing" form.
//
// Extracted so the due field can be tested without standing up a session: the
// bug it fixes was invisible in the markup and only showed up an hour later in
// somebody's day.
//
// The due field is a picker, and the value posted is an instant. It used to be
// a free-text box hinting "2026-08-09 09:00", which ParseDue read with no
// timezone — so Go parsed it as UTC and somebody in London typing 09:00 got a
// task due at 10:00 their time. Silently wrong by an hour is the worst kind of
// wrong for a deadline: nothing looks broken until you miss something. The
// datetime-local value is the browser's local time, and the script converts it
// to an RFC3339 instant on submit, which ParseDue already accepts. Same shape
// as the events form, because it is the same problem.
// The form is a column, not a row of equal columns.
//
// It used to be one auto-fit grid, so the title, the detail, the due picker,
// the assign checkbox and the button all competed for the same track width.
// The due picker ended up too narrow to read the date it was showing, and the
// checkbox — which the global input rule was sizing like a text field — sat a
// long way from the words it belonged to. Giving each its own line costs
// nothing and removes both problems.
func addForm(csrf string) string {
	return fmt.Sprintf(`<form method="POST" action="/tasks" class="form record-editor" onsubmit="var d=this.duelocal.value;this.due.value=d?new Date(d).toISOString():''">
  <input type="hidden" name="_csrf" value="%s">
  <input type="hidden" name="due" value="">
  <label class="field-label">What needs doing?<input name="title" required></label>
  <label class="field-label">Detail (optional)<input name="detail"></label>
  <div class="form-row">
    <label class="field-label">Due <input type="datetime-local" name="duelocal"></label>
  </div>
  <label class="field-label form-check"><input type="checkbox" name="assign" value="agent"> <span>Give it to the agent — it starts working on this now</span></label>
<div class="form-actions"><button type="submit">Add</button></div>
</form>`, html.EscapeString(csrf))
}

// ApplyAction changes the original task, with ownership enforced by each operation.
func ApplyAction(owner, id, action string) error {
	var actErr error
	switch {
	case action == "done":
		_, actErr = Update(owner, id, "", "", StatusDone, "", "")
	case action == "reopen":
		_, actErr = Update(owner, id, "", "", StatusTodo, "", "")
	case action == "assign":
		_, actErr = Update(owner, id, "", "", "", Agent, "")
	case action == "unassign":
		_, actErr = Update(owner, id, "", "", "", Me, "")
	case action == "run":
		actErr = Run(owner, id)
	case action == "delete":
		actErr = Remove(owner, id)
	default:
		return fmt.Errorf("unknown action")
	}

	return actErr
}
