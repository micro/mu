package studio

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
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
	body := workflowsHTML(owner)
	for _, marker := range []string{"&lt;Brief&gt;", "&lt;My schedule&gt;", "1 agent call", "Workflow templates", "New scheduled task"} {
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
	if !strings.Contains(workflowsHTML(owner), "No workflow templates are installed") {
		t.Fatal("missing standalone empty state")
	}
}
