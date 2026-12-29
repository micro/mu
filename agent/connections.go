package agent

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"html"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/data"
	"mu/internal/thread"
)

type accountConnections struct {
	Default string
	Items   []connection
}

var connectionMu sync.Mutex

func connectionFile(owner string) string {
	return fmt.Sprintf("connections/%x.json", sha256.Sum256([]byte(owner)))
}
func init() {
	auth.AccountDeleteHooks = append(auth.AccountDeleteHooks, func(owner string) {
		connectionMu.Lock()
		defer connectionMu.Unlock()
		_ = data.DeleteFile(connectionFile(owner))
	})
}
func readConnections(owner string) (accountConnections, error) {
	var c accountConnections
	e := data.LoadJSON(connectionFile(owner), &c)
	if os.IsNotExist(e) {
		e = nil
	}
	return c, e
}
func connections(owner string) accountConnections {
	c, e := readConnections(owner)
	if e != nil {
		return accountConnections{}
	}
	return c
}
func (c accountConnections) get(id string) *connection {
	for i := range c.Items {
		if c.Items[i].ID == id {
			return &c.Items[i]
		}
	}
	return nil
}
func (c accountConnections) hasTool(alias string) bool {
	for _, item := range c.Items {
		for _, t := range item.Tools {
			if item.alias(t) == alias {
				return true
			}
		}
	}
	return false
}
func (a *Agent) grants(alias string) bool {
	return slices.Contains(strings.Split(a.RemoteTools, ","), alias)
}
func DefaultAgent(owner string) string {
	if owner == "" {
		return ""
	}
	id := connections(owner).Default
	if id != "" {
		if a := For(owner, id); a.Ready() && a.Kind == Hosted {
			return id
		}
	}
	return ""
}
func defaultConversation(owner string) (string, string, *thread.Thread) {
	id := DefaultAgent(owner)
	if id == "" {
		return "", "Micro", thread.Root(owner)
	}
	t := thread.Open(owner, thread.WebClient, "assistant:"+id)
	thread.SetAgent(owner, t.ID, id)
	return id, agentTitle(owner, id), t
}

// HandleConnection is called only after the account page requires a session.
func HandleConnection(w http.ResponseWriter, r *http.Request, owner string) bool {
	if r.Method != "POST" || r.URL.Path != "/account" || r.URL.Query().Get("settings") != "agents" {
		return false
	}
	if !auth.StrictCSRF(r) || auth.TokenFromRequest(r) != nil {
		http.Error(w, "Session required", 403)
		return true
	}
	if err := changeConnection(r, owner); err != nil {
		http.Error(w, err.Error(), 400)
		return true
	}
	http.Redirect(w, r, "/account#connections", 303)
	return true
}
func changeConnection(r *http.Request, owner string) error {
	op := r.PostFormValue("operation")
	id := r.PostFormValue("id")
	var item connection
	switch op {
	case "model", "mcp":
		item = connection{ID: fmt.Sprintf("%x", makeID()), Name: strings.TrimSpace(r.PostFormValue("name")), URL: strings.TrimRight(strings.TrimSpace(r.PostFormValue("endpoint")), "/"), Token: strings.TrimSpace(r.PostFormValue("token"))}
		if len(item.Name) == 0 || len(item.Name) > 80 || len(item.URL) > 2048 || len(item.Token) > 8192 || strings.ContainsAny(item.Token, "\r\n") {
			return errors.New("invalid connection details")
		}
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		if _, err := item.request(ctx, nil); err != nil {
			return err
		}
		if op == "model" {
			item.Model = strings.TrimSpace(r.PostFormValue("model"))
			if item.Model == "" || len(item.Model) > 200 || item.Token == "" {
				return errors.New("enter a model ID and API key")
			}
		} else if err := item.discover(ctx); err != nil {
			return err
		}
	case "default":
		if id != "" {
			if a := For(owner, id); !a.Ready() || a.Kind != Hosted {
				return errors.New("select one of your hosted agents")
			}
		}
	case "remove":
	default:
		return errors.New("unknown operation")
	}
	connectionMu.Lock()
	defer connectionMu.Unlock()
	c, e := readConnections(owner)
	if e != nil {
		return errors.New("cannot read connections")
	}
	switch op {
	case "default":
		c.Default = id
	case "remove":
		c.Items = slices.DeleteFunc(c.Items, func(v connection) bool { return v.ID == id })
	default:
		if len(c.Items) >= 16 {
			return errors.New("remove a connection first")
		}
		c.Items = append(c.Items, item)
	}
	if data.SaveJSON(connectionFile(owner), c) != nil {
		return errors.New("could not save connections")
	}
	return nil
}
func makeID() []byte { var b [8]byte; rand.Read(b[:]); return b[:] }
func ConnectionSettings(owner, csrf string) string {
	c := connections(owner)
	start := `<form class="form page-stack" method="post" action="/account?settings=agents">` + app.CSRFField(csrf)
	var b strings.Builder
	b.WriteString(`<section class="record-card"><h3>Default assistant</h3>` + start + `<label class="field-label">Assistant<select name="id"><option value="">Micro</option>`)
	for _, a := range Agents(owner) {
		if a.Ready() && a.Kind == Hosted {
			sel := ""
			if a.ID == c.Default {
				sel = " selected"
			}
			b.WriteString(`<option value="` + html.EscapeString(a.ID) + `"` + sel + `>` + html.EscapeString(a.Name) + `</option>`)
		}
	}
	b.WriteString(`</select></label><p class="text-muted">For Home, the console, new chats, agent mail and text messages. Each assistant has its own Home conversation.</p><div class="form-actions"><button name="operation" value="default">Save assistant</button><a href="/studio?view=agents">Manage agents</a></div></form></section>`)
	for _, kind := range []string{"model", "mcp"} {
		title, placeholder, fields := "MCP servers", "https://example.com/mcp", ""
		if kind == "model" {
			title, placeholder, fields = "Model providers", "https://example.com/v1", `<label>OpenAI-compatible model ID<input name="model" required></label>`
		}
		b.WriteString(`<section class="record-card"><h3>` + title + `</h3>`)
		for _, v := range c.Items {
			if (kind == "model") != (v.Model != "") {
				continue
			}
			detail := v.Model
			if detail == "" {
				detail = fmt.Sprintf("%d tools", len(v.Tools))
			}
			b.WriteString(start + `<input type="hidden" name="id" value="` + v.ID + `"><div class="form-actions"><span>` + html.EscapeString(v.Name+" · "+detail) + `</span><button class="link-button" name="operation" value="remove">Disconnect</button></div></form>`)
		}
		b.WriteString(`<details><summary>Add connection</summary>` + start + `<label>Name<input name="name" required maxlength="80"></label><label>HTTPS endpoint<input name="endpoint" type="url" required placeholder="` + placeholder + `"></label>` + fields + `<label>Bearer token or API key<input type="password" name="token" autocomplete="new-password"></label><p class="text-muted">Only connect providers you trust. Credentials are stored on this server. Select a model or individual tools when editing your agent.</p><div class="form-actions"><button name="operation" value="` + kind + `">Connect</button></div></form></details></section>`)
	}
	return b.String()
}
func remoteFields(owner, id string) string {
	a := For(owner, id)
	var b strings.Builder
	b.WriteString(`<input type="hidden" id="remote-settings"><details><summary>External tools</summary><p>Selected servers receive tool arguments. Your model can see conversation context and tool results. <a href="/account#connections">Manage connections</a></p>`)
	for _, c := range connections(owner).Items {
		if c.Model != "" {
			continue
		}
		b.WriteString("<fieldset><legend>" + html.EscapeString(c.Name) + "</legend>")
		for _, t := range c.Tools {
			key := c.alias(t)
			checked := ""
			if a != nil && a.grants(key) {
				checked = " checked"
			}
			b.WriteString(`<label class="choice"><input type="checkbox" name="remote" value="` + key + `"` + checked + `>` + html.EscapeString(t.Name) + `</label>`)
		}
		b.WriteString("</fieldset>")
	}
	return b.String() + "</details>"
}
