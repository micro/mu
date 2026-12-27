package code

import (
	"fmt"
	"html"
	"net/http"
	"strings"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/container"
	"mu/internal/quota"
	"mu/internal/service"
	"mu/service/shell"
)

// Handler serves the account's Git workspace. Opening the page never starts a machine.
func Handler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		app.MethodNotAllowed(w, r)
		return
	}
	_, acc, err := auth.RequireSession(r)
	if err != nil {
		app.RedirectToLogin(w, r)
		return
	}
	if auth.TokenFromRequest(r) != nil || r.Header.Get("Authorization") != "" || r.Header.Get("X-Micro-Token") != "" {
		app.Forbidden(w, r, "Use a browser session to manage repositories.")
		return
	}
	auth.SetCSRFCookie(w, r)
	var req GitRequest
	if r.Method == http.MethodPost {
		r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
		if r.ParseForm() != nil || !auth.StrictCSRF(r) {
			app.Forbidden(w, r, "Refresh Code before submitting.")
			return
		}
		if auth.CheckPostRate(acc.ID) != nil {
			app.Error(w, r, 429, "Try again later.")
			return
		}
		req = GitRequest{Action: r.PostForm.Get("action"), Project: strings.TrimSpace(r.PostForm.Get("project")), Repository: strings.TrimSpace(r.PostForm.Get("repository")), Branch: strings.TrimSpace(r.PostForm.Get("branch")), Message: r.PostForm.Get("message")}
		if req.Action == "clone" && req.Project == "" {
			parts := strings.Split(strings.TrimSuffix(req.Repository, ".git"), "/")
			if last := parts[len(parts)-1]; name.MatchString(last) {
				req.Project = last
			}
		}
	}
	q := r.URL.Query()
	repo := q.Get("repo")
	view := q.Get("view")
	if (r.Method == http.MethodGet && view != "git") || (r.Method == http.MethodPost && view == "search") {
		ctx := service.WithAccount(r.Context(), acc.ID)
		query := strings.TrimSpace(r.PostForm.Get("q"))
		if len(query) > 256 {
			app.BadRequest(w, r, "Search up to 256 bytes.")
			return
		}
		var body string
		if repo != "" {
			body = repository(ctx, repo, q.Get("path"))
		} else {
			body = browse(ctx, auth.CSRFToken(r), q.Get("language"), query)
		}
		app.Respond(w, r, app.Response{Title: "Code", Description: Spec.Description, HTML: `<div class="page-stack">` + body + `</div>`})
		return
	}
	body := ""
	if !shell.Configured() {
		body = app.Problem("Git needs a workspace on this server. " + container.Reason())
	} else {
		result := ""
		if r.Method == http.MethodPost {
			var rsp GitResponse
			if _, err = command(&req); err == nil {
				err = quota.Run(acc.ID, quota.OpShellRun, func() error {
					return (Server{}).Git(service.WithAccount(r.Context(), acc.ID), &req, &rsp)
				})
			}
			if err != nil {
				result = app.Problem(err.Error())
			} else {
				result = gitResult(req, rsp)
			}
		}
		body = workspace(auth.CSRFToken(r), req.Project, result, repo)
	}
	app.Respond(w, r, app.Response{Title: "Code", Description: Spec.Description, HTML: `<div class="page-stack"><a href="/code">Back to Code</a>` + body + `</div>`})
}

func gitResult(req GitRequest, rsp GitResponse) string {
	title := req.Project + " · " + req.Action
	status := app.Notice(title + " complete")
	if rsp.Code != 0 {
		status = app.Problem(fmt.Sprintf("%s failed (exit %d)", title, rsp.Code))
	}
	if rsp.Output != "" {
		status += `<pre style="white-space:pre-wrap;overflow-wrap:anywhere;max-height:50vh;overflow:auto">` + html.EscapeString(rsp.Output) + `</pre>`
	}
	return status
}

func workspace(token, project, result, repo string) string {
	if !validRepo(repo) {
		repo = ""
	}
	form := `<form class="form" method="post" action="/code">` + app.CSRFField(token)
	cost := ""
	if quota.Charging() {
		n := quota.OperationCost(quota.OpShellRun)
		unit := "credits"
		if n == 1 {
			unit = "credit"
		}
		cost = app.Note(fmt.Sprintf("Each Git command costs %d %s.", n, unit))
	}
	clone := app.Section("Clone from GitHub", form+
		app.Field{Name: "repository", Value: repo, Label: "Public repository", Placeholder: "micro/mu", Required: true, Wide: true}.HTML()+
		app.Field{Name: "project", Label: "Folder (optional)", Placeholder: "Defaults to the repository name", Max: 100, Wide: true}.HTML()+
		`<div class="form-actions"><button name="action" value="clone">Clone</button></div></form>`)
	local := app.Section("Workspace", form+
		app.Field{Name: "project", Label: "Repository folder", Placeholder: "mu", Value: project, Required: true, Wide: true, Max: 100}.HTML()+
		`<div class="form-actions"><button name="action" value="status">Status</button><button name="action" value="log">History</button><button name="action" value="diff">Diff</button><button name="action" value="pull">Pull</button></div>`+
		app.Note("Pull applies fast-forward updates only.")+
		`<details><summary>New branch</summary>`+app.Field{Name: "branch", Label: "Branch name", Max: 100, Wide: true}.HTML()+`<button name="action" value="branch">Create and switch</button></details>
 <details><summary>Commit staged changes</summary>`+app.Field{Name: "message", Label: "Commit message", Max: 1024, Wide: true}.HTML()+`<button name="action" value="commit">Commit</button></details></form>`+
		app.NoteHTML(`Use <a href="/shell">Shell</a> to edit and stage files.`))
	if project != "" {
		return cost + result + local + clone
	}
	return cost + result + clone + local
}
