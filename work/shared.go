package work

import (
	"html"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"mu/agent"
	"mu/internal/api"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/group"
	"mu/service/tasks"
)

func sharedURL(id string) string { return "/work?group=" + url.QueryEscape(id) }
func sharedAssignee(t *tasks.Task, actor string) string {
	if t.Member == actor {
		return "Me"
	}
	if t.Member != "" {
		return t.Member
	}
	if t.Agent == "" {
		return agent.DefaultName()
	}
	return agent.NameOf(t.Owner, t.Agent)
}

func groupPicker(groups []group.Group, current string) string {
	var options strings.Builder
	for _, g := range groups {
		if g.Encrypted {
			continue
		}
		selected := ""
		if current == g.ID {
			selected = " selected"
		}
		options.WriteString(`<option value="` + sharedURL(g.ID) + `"` + selected + `>` + html.EscapeString(g.Name) + `</option>`)
	}
	if options.Len() == 0 {
		return ""
	}
	return `<select aria-label="Work scope" onchange="location.href=this.value"><option value="/work">My work</option>` + options.String() + `</select>`
}

func sharedPage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	_, acc, err := auth.RequireSession(r)
	if err != nil || auth.TokenFromRequest(r) != nil || r.Header.Get("Authorization") != "" || r.Header.Get(api.TokenHeader) != "" || app.WantsJSON(r) || app.SendsJSON(r) {
		app.Forbidden(w, r, "Shared work requires a browser session.")
		return
	}
	id := r.URL.Query().Get("group")
	g, err := group.Read(id, acc.ID)
	if err != nil || g.Encrypted {
		app.NotFound(w, r, "Shared work unavailable")
		return
	}
	base := sharedURL(id)
	owner := group.Scope(id)
	if r.Method == "POST" {
		r.Body = http.MaxBytesReader(w, r.Body, 32768)
		if r.ParseForm() != nil || !auth.StrictCSRF(r) || r.PostFormValue("group") != id {
			app.Forbidden(w, r, "Invalid form")
			return
		}
		if auth.CheckPostRate(acc.ID) != nil {
			http.Error(w, "Please try again later", 429)
			return
		}
		switch r.PostFormValue("action") {
		case "assign":
			target := r.PostFormValue("target")
			if ref, ok := strings.CutPrefix(target, "agent:"); ok && ref != "" && !agent.For(owner, ref).Ready() {
				app.BadRequest(w, r, "Choose a group agent")
				return
			}
			_, err = tasks.AssignGroup(id, acc.ID, r.PostFormValue("prompt"), target)
		case "done":
			err = tasks.CompleteGroup(id, acc.ID, r.PostFormValue("task"), r.PostFormValue("result"))
		default:
			app.BadRequest(w, r, "Unknown action")
			return
		}
		if err != nil {
			app.BadRequest(w, r, "Could not update shared work. Check the assignment and permissions.")
			return
		}
		http.Redirect(w, r, base, 303)
		return
	}
	if r.Method != "GET" {
		app.MethodNotAllowed(w, r)
		return
	}
	auth.SetCSRFCookie(w, r)
	esc := html.EscapeString
	form := `<form class="form" method="post" action="` + base + `">` + app.CSRFField(auth.CSRFToken(r)) + `<input type="hidden" name="group" value="` + esc(id) + `">`
	if r.URL.Query().Get("view") == "new" {
		var members []string
		for m := range g.Members {
			if m != acc.ID {
				members = append(members, m)
			}
		}
		sort.Strings(members)
		options := []app.Option{{Value: "member:" + acc.ID, Label: "Me", On: true}}
		for _, m := range members {
			options = append(options, app.Option{Value: "member:" + m, Label: m})
		}
		if group.AllowedAI(g, acc.ID) {
			options = append(options, app.Option{Value: "agent:", Label: agent.DefaultName() + " (agent)"})
			for _, a := range agent.Agents(owner) {
				if a.Ready() {
					options = append(options, app.Option{Value: "agent:" + a.ID, Label: a.Name + " (agent)"})
				}
			}
		}
		body := form + `<p>Everyone in ` + esc(g.Name) + ` can see this task and its result.</p>` + app.Field{Name: "prompt", Label: "What needs doing?", Rows: 4, Required: true, Max: 8000, Wide: true}.HTML() + app.Field{Name: "target", Label: "Assign to", Options: options}.HTML() + `<button name="action" value="assign">Create task</button></form>`
		app.Respond(w, r, app.Response{Title: "New task", HTML: app.EditorPage(base, g.Name, body)})
		return
	}
	groups, _, err := group.List(acc.ID)
	if err != nil {
		app.Error(w, r, 503, "Could not load groups")
		return
	}
	history := r.URL.Query().Get("view") == "history"
	active := "tasks"
	actions := app.ActionLink(base+"&view=new", "New task")
	if history {
		active = "history"
		actions = ""
	}
	nav := app.ViewNavigation("Work views", active, []app.ViewLink{{Key: "tasks", Label: "Tasks", URL: base}, {Key: "history", Label: "History", URL: base + "&view=history"}}, false)
	items, err := tasks.WorkItems(owner, func(t *tasks.Task) bool { return t.AssignedBy != "" && finished(t.Status) == history })
	if err != nil {
		app.Error(w, r, 503, "Could not load work")
		return
	}
	var b strings.Builder
	b.WriteString(app.PageControls("", nav, actions) + groupPicker(groups, id))
	if len(items) == 0 {
		b.WriteString(`<p class="text-muted">No tasks here yet.</p>`)
	}
	for _, t := range items {
		b.WriteString(`<article class="record-card" id="task-` + esc(t.ID) + `"><h3>` + esc(t.Title) + `</h3><div class="metadata-row">` + badge(t.Status) + `<span>Assigned to ` + esc(sharedAssignee(t, acc.ID)) + ` by ` + esc(t.AssignedBy) + `</span></div>`)
		if t.Result != "" {
			b.WriteString(`<p class="text-prewrap">` + esc(t.Result) + `</p>`)
		}
		if t.Member != "" && t.Status == tasks.StatusTodo && (t.Member == acc.ID || group.Admin(id, acc.ID)) {
			b.WriteString(form + `<input type="hidden" name="task" value="` + esc(t.ID) + `"><input aria-label="Result" name="result" placeholder="Result (optional)"><button name="action" value="done">Mark done</button></form>`)
		}
		b.WriteString("</article>")
	}
	app.Respond(w, r, app.Response{Title: "Work", HTML: `<div class="page-stack">` + b.String() + `</div>`})
}
