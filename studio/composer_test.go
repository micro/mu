package studio

import (
	"github.com/google/uuid"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"mu/agent"
	"mu/internal/api"
	"mu/internal/auth"
	"mu/internal/service"
	"mu/service/events"
	"mu/service/web"
)

func TestStudioFocusedAgent(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner, other = "composer-member", "composer-other"
	for _, id := range []string{owner, other} {
		auth.SetAccountForTest(&auth.Account{ID: id, Name: id, Approved: true})
		defer auth.RemoveAccountForTest(id)
	}
	previous := api.Operations
	api.Operations = agent.PublicOperations()
	defer func() { api.Operations = previous }()
	if err := service.Register(web.Spec); err != nil {
		t.Fatal(err)
	}

	sessions := map[string]string{}
	for _, id := range []string{owner, other} {
		s, err := auth.CreateSession(id)
		if err != nil {
			t.Fatal(err)
		}
		sessions[id] = s.Token
		defer auth.EndSession(s.Token)
	}
	do := func(method, id, path string, data url.Values, csrf bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(data.Encode()))
		r.AddCookie(&http.Cookie{Name: "session", Value: sessions[id]})
		if method == "POST" {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			if csrf {
				r.Header.Set("X-CSRF-Token", auth.CSRFToken(r))
			}
		}
		w := httptest.NewRecorder()
		Handler(w, r)
		return w
	}
	const list = "/studio?view=agents"
	const editor = list + "&new=1"
	collection := do("GET", owner, list, nil, false)
	if collection.Code != 200 || strings.Contains(collection.Body.String(), `name="services"`) || !strings.Contains(collection.Body.String(), `href="/studio?view=agents&amp;new=1"`) || !strings.Contains(collection.Body.String(), `class="card-grid"`) {
		t.Fatal("collection must link to a separate editor and use card grid")
	}
	get := do("GET", owner, editor, nil, false)
	for _, marker := range []string{`name="_csrf"`, `name="services" value="web"`, `name="prompt"`, `class="editor-page"`, `href="/studio?view=agents"`} {
		if get.Code != 200 || !strings.Contains(get.Body.String(), marker) {
			t.Fatalf("missing %q (status %d)", marker, get.Code)
		}
	}
	if strings.Contains(get.Body.String(), `href="/agent/new"`) {
		t.Fatal("ordinary account must not be directed to operator editor")
	}
	form := url.Values{"name": {"<Research>"}, "prompt": {"Find public sources."}}
	if w := do("POST", owner, editor, form, false); w.Code != 403 {
		t.Fatalf("missing CSRF: %d", w.Code)
	}
	if w := do("POST", owner, editor, form, true); w.Code != 400 {
		t.Fatalf("missing scope: %d", w.Code)
	}
	form.Set("services", "not-a-service")
	if w := do("POST", owner, editor, form, true); w.Code != 400 {
		t.Fatalf("unknown scope: %d", w.Code)
	}
	form.Set("services", "web")
	if w := do("POST", owner, editor, form, true); w.Code != 303 || w.Header().Get("Location") != "/studio?view=agents" {
		t.Fatalf("create: %d %s", w.Code, w.Body.String())
	}
	mine := agent.Agents(owner)
	if len(mine) != 1 || !reflect.DeepEqual(mine[0].Services, []string{"web"}) || mine[0].Prompt != "Find public sources." {
		t.Fatalf("unexpected created agent: %+v", mine)
	}
	if w := do("GET", owner, list, nil, false); !strings.Contains(w.Body.String(), "&lt;Research&gt;") || !strings.Contains(w.Body.String(), `class="record-card section-stack"`) {
		t.Fatal("owned agent missing")
	}
	if w := do("GET", other, list, nil, false); strings.Contains(w.Body.String(), "&lt;Research&gt;") || len(agent.Agents(other)) != 0 {
		t.Fatal("another owner's agent was exposed")
	}
}

func TestStudioWorkflowsAndSchedules(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	root := t.TempDir()
	t.Setenv("MU_CATALOGUE_DIR", root)
	meta := "---\n" + `{"name":"<Brief>","description":"Summarise notes","example":"A note","services":[]}` + "\n---\n"
	for path, contents := range map[string]string{
		"agents/brief/AGENT.md":       meta + "Private instruction",
		"workflows/daily/WORKFLOW.md": meta + "1. brief | Summarise",
	} {
		dir := root + "/" + path[:strings.LastIndex(path, "/")]
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(root+"/"+path, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	const owner, other = "composer-schedule-owner", "composer-schedule-other"
	defer events.DeleteAll(owner)
	defer events.DeleteAll(other)
	if _, err := events.CreateStanding(owner, "<My schedule>", time.Now().Add(time.Hour), "", 30, "daily", "Summarise"); err != nil {
		t.Fatal(err)
	}
	if _, err := events.CreateStanding(other, "Other private schedule", time.Now().Add(time.Hour), "", 30, "daily", "Summarise"); err != nil {
		t.Fatal(err)
	}
	body := workflowsHTML(owner, "")
	if strings.Index(body, "Runs and schedules") < 0 || strings.Index(body, "Scheduled updates") < 0 || strings.Index(body, "Runs and schedules") > strings.Index(body, "Workflow templates") || strings.Index(body, "Scheduled updates") > strings.Index(body, "Workflow templates") {
		t.Fatal("active work must precede templates")
	}
	for _, marker := range []string{"&lt;Brief&gt;", "&lt;My schedule&gt;", "1 agent call", "Workflow templates", "New update"} {
		if !strings.Contains(body, marker) {
			t.Fatalf("missing %q", marker)
		}
	}
	for _, secret := range []string{"Other private schedule", "Private instruction", "<Brief>"} {
		if strings.Contains(body, secret) {
			t.Fatalf("exposed %q", secret)
		}
	}
	t.Setenv("MU_CATALOGUE_DIR", "")
	if !strings.Contains(workflowsHTML(owner, ""), "No workflow templates are installed") {
		t.Fatal("missing standalone empty state")
	}
}

func TestStudioWorkflowAuthoringAndQueue(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("MU_CATALOGUE_DIR", "")
	const owner, other = "studio-workflow-owner", "studio-workflow-other"
	sessions := map[string]string{}
	for _, id := range []string{owner, other} {
		auth.SetAccountForTest(&auth.Account{ID: id, Approved: true, Admin: true, Zone: "Europe/London"})
		defer auth.RemoveAccountForTest(id)
		defer events.DeleteAll(id)
		s, err := auth.CreateSession(id)
		if err != nil {
			t.Fatal(err)
		}
		sessions[id] = s.Token
		defer auth.EndSession(s.Token)
	}
	do := func(method, who, path string, form url.Values, csrf bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(form.Encode()))
		r.AddCookie(&http.Cookie{Name: "session", Value: sessions[who]})
		if method == "POST" {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			if csrf {
				r.Header.Set("X-CSRF-Token", auth.CSRFToken(r))
			}
		}
		w := httptest.NewRecorder()
		Handler(w, r)
		return w
	}
	editor := do("GET", owner, workflowURL+"&mode=new", nil, false)
	for _, want := range []string{"New workflow", "Micro (text only)", `name="document"`, `name="action" value="save"`, `<div class="editor-page"><nav class="form-actions" aria-label="Back"><a href="/studio?view=workflows">Workflows</a></nav>`} {
		if editor.Code != 200 || !strings.Contains(editor.Body.String(), want) {
			t.Fatal("editor missing", want, editor.Code)
		}
	}
	form := url.Values{"action": {"save"}, "document": {"# Private <brief>\n\nSecret note"}, "assistant": {"micro-text"}}
	if w := do("POST", owner, workflowURL, form, false); w.Code != 403 {
		t.Fatal("missing CSRF", w.Code)
	}
	created := do("POST", owner, workflowURL, form, true)
	if created.Code != 303 {
		t.Fatal(created.Code, created.Body.String())
	}
	path := created.Header().Get("Location")
	edit := do("GET", owner, path+"&mode=edit", nil, false)
	for _, want := range []string{"Edit workflow", "Private &lt;brief&gt;", "Secret note", `<div class="editor-page"><nav class="form-actions" aria-label="Back"><a href="/studio?view=workflows">Workflows</a></nav>`} {
		if edit.Code != 200 || !strings.Contains(edit.Body.String(), want) {
			t.Fatal("edit missing", want, edit.Code)
		}
	}
	detail := do("GET", owner, path, nil, false)
	for _, want := range []string{"Private &lt;brief&gt;", "Secret note", "Run now", "Schedule workflow", "Europe/London"} {
		if detail.Code != 200 || !strings.Contains(detail.Body.String(), want) {
			t.Fatal("detail missing", want, detail.Code)
		}
	}
	if w := do("GET", other, path, nil, false); w.Code != 404 || strings.Contains(w.Body.String(), "Secret note") {
		t.Fatal("foreign workflow visible", w.Code)
	}
	own, _, err := agent.ListWorkflows(owner)
	if err != nil || len(own) != 1 {
		t.Fatal(own, err)
	}
	_, q, err := agent.QuoteWorkflow(owner, own[0].Ref)
	if err != nil {
		t.Fatal(err)
	}
	run := url.Values{"action": {"run"}, "workflow": {own[0].Ref}, "input": {"New private input"}, "revision": {q.Revision}, "calls": {strconv.Itoa(q.Calls)}, "credits": {strconv.Itoa(q.Credits)}, "key": {uuid.NewString()}}
	if w := do("POST", owner, workflowURL, run, true); w.Code != 303 || w.Header().Get("Location") != workflowURL+"#run-"+run.Get("key") {
		t.Fatal("run was not queued", w.Code, w.Body.String())
	}
	if w := do("POST", owner, workflowURL, run, true); w.Code != 303 || len(events.List(owner)) != 1 {
		t.Fatal("run was duplicated", w.Code)
	}
	body := do("GET", owner, workflowURL, nil, false).Body.String()
	if !strings.Contains(body, "Runs and schedules") || !strings.Contains(body, "Private &lt;brief&gt;") || strings.Contains(body, "New private input") {
		t.Fatal("run list missing or leaked input")
	}
	id := events.List(owner)[0].ID
	if w := do("POST", other, workflowURL, url.Values{"action": {"cancel"}, "id": {id}}, true); w.Code != 404 {
		t.Fatal("foreign cancellation", w.Code)
	}
	if w := do("POST", owner, workflowURL, url.Values{"action": {"cancel"}, "id": {id}}, true); w.Code != 303 || !events.List(owner)[0].Paused {
		t.Fatal("cancel failed", w.Code)
	}
	if w := do("POST", owner, workflowURL, url.Values{"action": {"dismiss"}, "id": {id}}, true); w.Code != 303 || !events.List(owner)[0].WorkflowHidden {
		t.Fatal("dismiss failed", w.Code)
	}
	if w := do("POST", owner, workflowURL, run, true); w.Code != 303 || len(events.List(owner)) != 1 || !events.List(owner)[0].WorkflowHidden {
		t.Fatal("dismissed run replayed", w.Code)
	}
}

func TestWorkflowDocument(t *testing.T) {
	var w agent.Workflow
	raw := "# Learn Arabic\n\n## Practice\n\n- Teach three words\n- Ask one question"
	if err := applyDocument(&w, strings.ReplaceAll(raw, "\n", "\r\n"), ""); err != nil || workflowDocument(w) != raw || len(w.Steps) != 1 || w.Steps[0].Agent != "micro-text" {
		t.Fatal(w, err)
	}
	w.Steps = append(w.Steps, agent.WorkflowStep{Agent: "agent/tutor", Instruction: "Review"})
	if err := applyDocument(&w, workflowDocument(w), "other"); err != nil || w.Steps[1].Agent != "agent/tutor" {
		t.Fatal(w, err)
	}
	if applyDocument(&w, raw, "") == nil || applyDocument(&w, "# No instructions", "") == nil {
		t.Fatal("lost an assistant or accepted empty instructions")
	}
}
