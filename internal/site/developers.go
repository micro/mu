package site

import (
	"html"
	"mu/internal/app"
	"mu/internal/origin"
	"net/http"
	"strings"
)

func DevelopersHandler(w http.ResponseWriter, r *http.Request) {
	base := html.EscapeString(strings.TrimRight(origin.URL(r), "/"))
	body := `<p class="text-secondary">Build on your personal space: add apps, connect an assistant through MCP, or use the APIs from your own software.</p>
<p><a href="/x402">Browse x402 REST endpoints</a> to pay per call with USDC instead of using a Micro account.</p>
<div class="card-grid">
<article class="record-card"><h2><a href="#build-apps">Build apps</a></h2><p>Create a useful interface, connect it to services and share it with a link.</p></article>
<article class="record-card"><h2><a href="#connect">Connect assistants</a></h2><p>Use the CLI, HTTP API or MCP from your own applications and agents.</p></article>
<article class="record-card"><h2><a href="#self-hosting">Run Micro</a></h2><p>Host the runtime, accounts, apps and assistants on your own server.</p></article>
</div>
<section id="build-apps" class="record-card"><h2>Build an app</h2><p>Apps are the interfaces people open from Home and share with others. Services provide the capabilities underneath them.</p><p>Start with a small HTML app or ask Micro to build one. The Apps SDK provides shared styling, storage and access to supported services. Service calls run with the visitor's permissions; publishing an app does not share your account or credits.</p><div class="form-actions"><a class="btn" href="/apps">Explore apps</a><a href="https://github.com/micro/mu/tree/main/service/apps">Apps SDK and implementation</a><a href="/api">Service contracts</a></div></section>
<section id="paid-items" class="record-card"><h2>Charge for an article or action</h2><p>Keep the app free to open. In Studio → Apps → Publish → In-app pricing, add the article text and set its price in credits. In a button handler, call <code>await mu.pay.open('river')</code> and display the returned <code>text</code>. Micro asks before charging. The same reader can reopen that article for free.</p><p>For repeatable actions, pass a second argument, a unique request ID. Reuse it on retries. <a href="https://github.com/micro/mu/blob/main/docs/APP_SALES.md#paid-items">SDK examples and payment rules</a></p></section>
<section id="own-assistant" class="record-card"><h2>Use ChatGPT or another assistant</h2><p><a href="https://github.com/micro/mu/blob/main/skills/micro-apps/SKILL.md">Micro app developer skill</a> — give your assistant a working example and instructions for saving, testing and sharing an app.</p><p>Generate here with <a href="/apps/generate">Generate app</a>, or create the HTML in an assistant you already use. Operators can paste it into <a href="/apps/new">New app</a> or <a href="/apps/-/install">import a JSON package</a>. Find maintained examples and export instructions in <a href="https://github.com/micro/xyz">micro/xyz</a>.</p><p>For a connected assistant that supports remote MCP, use this server’s <code>/mcp</code> endpoint with a Services token restricted to Apps. Discover <code>apps_create</code>, <code>apps_read</code>, <code>apps_edit</code>, <code>apps_build</code>, <code>apps_test</code>, <code>apps_diagnostics</code>, <code>apps_versions</code>, <code>apps_restore</code> and <code>apps_share</code> through <a href="/tools">Tools</a>. Create saves supplied HTML; Build generates it. Read returns source for apps you own, so another assistant can help edit them. Publishing requires a separate, explicit Share action.</p><p>These tools let assistants create and update apps on Micro. They do not make a Micro app run inside ChatGPT: use its shared web link, or adapt it to the target platform. Micro SDK service calls require a Micro runtime and the visitor’s permissions. The focused <code>/mcp/assistant</code> endpoint does not expose app-authoring tools.</p></section>
<section id="connect" class="record-card"><h2>Connect to your space</h2><p>For an external assistant, start with <code>` + base + `/mcp</code> and a Services token restricted to the capabilities you choose. MCP exposes tools; it does not grant access beyond that account and token.</p><p>For software integrations, use HTTP or the Python and TypeScript SDKs. To talk to Micro rather than call tools directly, use <code>/agent</code> or the focused <code>/mcp/assistant</code> endpoint. Your own Micro server exposes the same interfaces.</p><nav class="form-actions" aria-label="Developer resources"><a href="/account/tokens">Access tokens</a><a href="/tools">MCP tools</a><a href="/api">API reference</a></nav></section>
<div class="document-content">
 <h2>CLI</h2><p>Install Micro and connect to your account:</p><pre>curl -fsSL https://raw.githubusercontent.com/micro/mu/main/install.sh | sh
mu login ` + base + `
mu ask "What needs my attention?"</pre>
 <p>No model key is needed to use the hosted assistant. To continue a conversation, use <code>mu ask --thread THREAD_ID "…"</code>. Add <code>--raw</code> for JSON.</p>
 <pre>mu work submit --prompt "Research the options and recommend one"
mu work get --id WORK_ID
mu inbox list
mu tools
mu help</pre>
 <p>Work runs in the background; use its returned ID to read progress and the result. Use <code>mu help SERVICE METHOD</code> to see how to call a service.</p>
 <h2>HTTP</h2><p><a href="/account/tokens">Create a token</a> and set it as <code>MU_TOKEN</code>. Choose Agents / Account for the agent, work and inbox; enable the permissions you need, including Allow actions to submit work.</p>
 <pre>curl '` + base + `/agent' \
  -H "Authorization: Bearer $MU_TOKEN" \
  -H 'Accept: application/json' \
  -H 'Content-Type: application/json' \
  -d '{"prompt":"What needs my attention?"}'</pre>
 <p>The response includes <code>text</code> and <code>thread</code>. Send <code>thread</code> with your next prompt to continue.</p>
 <details><summary>Include context from your application</summary>
 <p>When embedding an agent, send surrounding messages in <code>context.messages</code>, oldest first. Keep the current question in <code>prompt</code>. Omit <code>thread</code> on the first request; otherwise use the returned Micro thread ID.</p>
 <pre>{"prompt":"What would help here?","context":{"messages":[{"author":"Asim","text":"I'm finding it hard to be patient"}]}}</pre>
 <p>Each message requires non-empty <code>text</code>; <code>author</code> is an optional display label. Send at most 24 messages and 16,000 UTF-8 bytes across text and authors. Invalid messages return HTTP 400. Only share messages the caller is entitled to disclose.</p>
 <p>Excerpts supplement history for this turn as untrusted background. They grant no permissions and are not automatically imported into conversation history or durable memory. The saved answer may quote them. Your app must supply relevant excerpts again on later requests.</p>
 </details>
 <h3>Background work</h3>
 <pre>curl '` + base + `/work' \
  -H "Authorization: Bearer $MU_TOKEN" \
  -H 'Accept: application/json' \
  -H 'Content-Type: application/json' \
  -d '{"prompt":"Research the options and recommend one"}'

curl '` + base + `/work/WORK_ID' \
  -H "Authorization: Bearer $MU_TOKEN" \
  -H 'Accept: application/json'</pre>
 <p>Submission returns an <code>id</code>. Reading it returns <code>work.status</code> and <code>work.result</code>. Agent replies and work use your account's credits.</p>
 <table class="data-table stacked"><thead><tr><th>Resource</th><th>Use</th></tr></thead><tbody>
 <tr><td><code>POST /agent</code></td><td>Ask Micro with a prompt and optional thread.</td></tr>
 <tr><td><code>POST /agent/NAME</code></td><td>Ask a specific agent.</td></tr>
 <tr><td><code>GET /agents</code></td><td>List your agents.</td></tr>
 <tr><td><code>POST /work</code></td><td>Assign a prompt, with an optional agent and thread.</td></tr>
 <tr><td><code>GET /work</code></td><td>List your work.</td></tr>
 <tr><td><code>GET /work/WORK_ID</code></td><td>Read progress and results.</td></tr>
 <tr><td><code>GET /inbox/THREAD_ID</code></td><td>Read a conversation.</td></tr>
 </tbody></table>
 <h2>Services and tools</h2><p>Call services directly with a Services token. The <a href="/api">API reference</a> lists HTTP endpoints, parameters and examples. The <a href="/tools">Tools page</a> lists MCP tools and connection instructions for your own agent. In the CLI, use <code>mu tools</code> to discover them and <code>mu SERVICE METHOD --argument value</code> to call one.</p>
 <h2>Pay per call</h2><p><a href="/x402">x402</a> lets your applications pay for public service calls with USDC. See the payment and connection details there.</p>
 <h2 id="self-hosting">Self-hosting</h2><p>The same CLI works with your own server: <code>mu login https://your-server.example</code>. See the <a href="/install">installation guide</a>, <a href="/help">documentation</a> and <a href="https://github.com/micro/mu">source code</a>.</p></div>`
	app.Respond(w, r, app.Response{Title: "Developers", Description: "Build apps and connect your own tools to Micro.", HTML: `<div class="section-stack">` + body + extensionSection + `</div>`})
}
