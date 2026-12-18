package api

// One tool, at an address of its own.
//
// Clicking a tool in the catalogue went to /mcp#tool-<name> — a fragment on the
// playground, which is one long page of every tool with a JSON-RPC console at
// the top. You arrived somewhere else, scrolled into the middle of a list, and
// the page you had been reading was gone. Three lenses, and the smallest unit
// in all of them had no page.
//
// It should have one, and not only for the click. If the tool is the unit that
// composes — services derive tools, agents call tools, an app calls tools — then
// it is the thing that needs a URL you can send somebody: /tools/mail_send is
// what you paste into a message when you are telling another developer what
// this instance can do. A fragment on a playground is not that.
//
// Derived, like everything else on these pages. This adds no list: the tool
// comes from api.Tools(), the price from internal/quota, the service from the
// name's own prefix. See tool/derive.go.

import (
	"fmt"
	"html"
	"net/http"
	"strconv"
	"strings"

	"mu/internal/app"
	"mu/internal/origin"
	"mu/internal/quota"
	"mu/internal/service"
	x402 "mu/x402/payment"
)

// ToolPageHandler serves /tools/<name>.
func ToolPageHandler(w http.ResponseWriter, r *http.Request) { ToolPage(w, r, true) }

// ToolPage optionally links to interactive service pages on hosts that serve them.
func ToolPage(w http.ResponseWriter, r *http.Request, serviceLinks bool) {
	serveToolPage(w, r, serviceLinks, nil, "")
}

// DeveloperToolPage adds host-specific examples to the shared reference.
func DeveloperToolPage(w http.ResponseWriter, r *http.Request, example func(Tool) string, guide string) {
	serveToolPage(w, r, false, example, guide)
}
func serveToolPage(w http.ResponseWriter, r *http.Request, serviceLinks bool, example func(Tool) string, guide string) {
	name := strings.Trim(strings.TrimPrefix(r.URL.Path, "/tools"), "/")
	if name == "" || strings.Contains(name, "/") {
		if !serviceLinks {
			app.NotFound(w, r, "Tool not found")
			return
		}
		ToolsPageHandler(w, r)
		return
	}

	var found *Tool
	for _, t := range Tools() {
		if t.Name == name {
			found = &t
			break
		}
		// An old name still resolves, because links to it exist and a rename
		// that breaks the address is a rename that costs more than it saved.
		for _, a := range t.Aliases {
			if a == name {
				found = &t
				break
			}
		}
	}
	if found == nil {
		app.NotFound(w, r, "no tool called "+name)
		return
	}

	sample := ""
	if example != nil {
		sample = example(*found)
	}
	app.Respond(w, r, app.Response{
		Title:       found.Name,
		Description: found.Description,
		HTML:        renderReference(*found, serviceLinks, origin.IsX402Host(r), sample, guide),
	})
}

// toolPage is what one tool is: what it does, what it costs, what it takes, what
// runs it, and how to call it.
func toolPage(t Tool) string { return toolPageWithLinks(t, true) }
func toolPageWithLinks(t Tool, serviceLinks bool) string {
	return renderToolPage(t, serviceLinks, false)
}
func renderToolPage(t Tool, serviceLinks, host bool) string {
	return renderReference(t, serviceLinks, host, "", "")
}
func renderReference(t Tool, serviceLinks, host bool, sample, guide string) string {
	var b strings.Builder
	b.WriteString(`<div class="tool-page">`)
	b.WriteString(app.Actions(app.TextLink("Tools", "/tools?view=services")))

	title := t.Name
	if sample != "" {
		title = strings.ReplaceAll(t.Name, "_", " ")
		title = strings.ToUpper(title[:1]) + title[1:]
	}
	b.WriteString(`<h1 class="tool-name">` + html.EscapeString(title) + `</h1>`)
	b.WriteString(`<p class="tool-lead">` + html.EscapeString(t.Description) + `</p>`)

	// What it costs, said as a sentence rather than a badge. A number in the
	// corner is something to look up; this is the thing somebody is deciding.
	cost := 0
	if t.WalletOp != "" && quota.Charging() {
		cost = quota.OperationCost(t.WalletOp)
	}
	b.WriteString(`<p class="tool-cost">`)
	if host && x402.Enabled() && quota.Charging() && PublicX402Tool(t) {
		fmt.Fprintf(&b, "<b>$%.2f per x402 call.</b>", float64(quota.PublicPrice(t.Name, t.WalletOp))/100)
		if cost > 0 && t.WalletOp != quota.OpAppPublish {
			fmt.Fprintf(&b, " Or %d %s from your account balance.", cost, creditWord(cost))
		}
	} else if cost > 0 {
		b.WriteString(`<b>` + strconv.Itoa(cost) + ` ` + creditWord(cost) + `</b> per call, ` +
			`from your balance.`)
		if x402.Enabled() && (!host || sample != "") {
			b.WriteString(` Or pay per request with x402 without an account.`)
		}
	} else {
		b.WriteString(`<b>No usage charge.</b> Account permissions and usage limits still apply.`)
	}
	b.WriteString(`</p>`)

	// What runs it. The point of the page: a tool is derived from a service,
	// and the service is where you find out what it actually does.
	if svc := serviceBehind(t.Name); svc != nil {
		where := html.EscapeString(svc.Description)
		link := html.EscapeString(svc.NavLabel())
		if serviceLinks && svc.Page != "" {
			link = `<a href="` + html.EscapeString(svc.Page) + `">` + link + `</a>`
		}
		b.WriteString(`<p class="tool-from">Runs on ` + link + ` — ` + where + `.</p>`)
	}

	if sample != "" {
		b.WriteString(`<div class="example-grid"><div>`)
	}
	if len(t.Params) > 0 {
		b.WriteString(`<h2 class="tool-h">Arguments</h2><table class="tool-args">`)
		b.WriteString(`<tr><th>Name</th><th>Type</th><th>What it is</th></tr>`)
		for _, p := range t.Params {
			req := ""
			if p.Required {
				req = `<span class="tool-req" title="Required">*</span>`
			}
			b.WriteString(`<tr><td><code>` + html.EscapeString(p.Name) + `</code>` + req +
				`</td><td>` + html.EscapeString(p.Type) + `</td><td>` +
				html.EscapeString(p.Description) + `</td></tr>`)
		}
		b.WriteString(`</table>`)
	}

	if sample != "" {
		b.WriteString(`<p>Use the MCP request with a connected client or send the REST request to see the payment terms.</p></div>` + sample + `</div>` + guide)
		if svc := serviceBehind(t.Name); svc != nil {
			b.WriteString("<h2>More from " + html.EscapeString(svc.NavLabel()) + "</h2>")
			for _, other := range mcpTools() {
				if !other.OperatorOnly && other.Name != t.Name && serviceOf(other.Name) == svc.Name {
					b.WriteString(`<a class="related" href="/tools/` + html.EscapeString(other.Name) + `">` + html.EscapeString(other.Name) + `</a> `)
				}
			}
		}
		b.WriteString(`<a class="related" href="/tools">All tools</a></div>`)
		return b.String()
	}
	// Three doors, one call. Worth showing together on the page about one tool,
	// because the fact that they are the same thing is the architecture and it
	// is not obvious from any single one of them.
	b.WriteString(`<h2 class="tool-h">Calling it</h2>`)
	b.WriteString(`<p class="tool-note">Three doors onto the same method. ` +
		`<code>/mcp</code> is what an agent speaks, ` +
		`<code>/api/v1</code> is what a program speaks, and the answer is identical.</p>`)
	b.WriteString(`<pre class="tool-call">` + html.EscapeString(exampleRequest(t)) + `</pre>`)
	if t.Path != "" {
		method := t.Method
		if method == "" {
			method = "POST"
		}
		b.WriteString(`<pre class="tool-call">` + html.EscapeString(method+" "+t.Path) + `</pre>`)
	}
	b.WriteString(`<p class="tool-note">Browse related tools in the ` +
		`<a href="/tools?view=services">service tools reference</a>.</p>`)

	b.WriteString(`</div>`)
	return b.String()
}

// serviceBehind is which service a tool was derived from.
//
// The prefix, because that is the rule rather than a lookup table: a tool is
// named service_method and TestNoMethodRepeatsItsService holds it. A tool whose
// prefix names nothing is one somebody registered by hand, which is the thing
// AGENTS.md says cannot happen — so nil here is a finding, not a fallback.
func serviceBehind(tool string) *service.Spec {
	name, _, ok := strings.Cut(tool, "_")
	if !ok {
		return nil
	}
	sp, found := service.SpecFor(name)
	if !found {
		return nil
	}
	return &sp
}
