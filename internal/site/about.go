package site

// What Micro does and the software behind it.
//
// Mu hosts the personal space. Micro is its built-in assistant.
// Keeping that distinction here matters because this is the one explanatory
// page a stranger may read before using the product.

import (
	"html"
	"net/http"
	"os"
	"strings"

	"mu/internal/app"
	"mu/internal/auth"
)

func AboutHandler(w http.ResponseWriter, r *http.Request) {
	tor := ""
	if onion := os.Getenv("TOR_ONION"); onion != "" {
		tor = `<a href="http://` + html.EscapeString(onion) + `">Tor</a>`
	}
	if HostedWorkspace(r) && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
		app.Respond(w, r, app.Response{
			Title:       "About",
			Description: "A personal workspace for apps, AI assistants, email and calendars.",
			HTML: `<div class="page-stack"><article class="record-card section-stack">
<h2>A personal workspace for everyday life</h2>
<p>Micro brings your apps, email and calendar together. Micro is the AI assistant built into your workspace.</p>
<h3>Start your day</h3>
<p>Open <a href="/">Home</a> to see what’s coming up, check your inbox and pick up where you left off in your favourite apps. Your Feed brings together updates like the weather, headlines and videos.</p>
<h3>Ask Micro for help</h3>
<p>Ask “What’s on my calendar tomorrow?” or “Remind me to put the bins out on Wednesday.” You can also create an agent with its own instructions and tools for a particular job.</p>
<h3>Use an app or make your own</h3>
<p>Explore <a href="/?view=apps">Apps</a> for tools, games and learning activities. In <a href="/studio">Studio</a>, describe what you need, like a maths game to practise number bonds. Try it, refine it and keep it private or share it with others.</p>
<h3>Choose where to run Micro</h3>
<p>Micro XYZ Ltd runs micro.mu. You can use this hosted service or <a href="/install">run Micro on your own server</a>. The <a href="https://github.com/micro/mu">source code is on GitHub</a>.</p>
<p><a href="/pricing">View pricing</a> · <a href="/developers">Developers</a> · <a href="/">Back to Home</a></p>` + tor + `
</article></div>`,
		})
		return
	}
	var b strings.Builder
	b.WriteString(`<div class="page-stack">`)
	b.WriteString(`<section class="record-card"><h2>Your personal space</h2>
<p>Micro is a self-hosted personal space for mail, apps and assistants. Open a learning game, keep a shopping list, return to a conversation or ask Micro for help.</p>
<p>Micro includes a built-in general-purpose assistant of the same name. You can use the hosted service here or run Micro on your own server and access it from your phone, tablet or computer.</p></section>
<section class="record-card"><h2>Your domain. Your space.</h2>
<p>A custom email domain is personal, but the account behind it often depends on a single provider. Losing that account can disrupt your mail, files and access to other services.</p>
<p>Micro is an attempt to bring that personal space onto a server you control. Keep your domain, choose your tools and connect the assistants you want to use. Personal computing’s sense of ownership, with access from your phone, tablet or computer.</p>
<p>The direction is an alternative for people using a business workspace for personal or family needs. Micro is still developing: it is not yet a complete replacement for Gmail, Google Drive or collaborative office tools.</p></section>
<section class="record-card"><h2>Use it yourself. Share what you choose.</h2>
<p>Apps give everyday tasks their own interface: a maths game for your child, a video playlist or a notebook. Share a public app by link so someone else can open it without signing up. Your private conversations and account stay separate.</p>
<p>Generate an app from a description, bring one you made with another assistant, or adapt an app from the <a href="https://github.com/micro/xyz">open apps repository</a>. Try generated apps before sharing them. Apps can use the server’s services, subject to the visitor’s permissions.</p></section>
<section class="record-card"><h2>Own the installation, keep it recoverable</h2>
<p>Micro runs the accounts, data and tools that make up your personal space. Apps provide interfaces, services provide capabilities such as search, files and video, and agents use permitted services to help with requests. Home and Inbox bring your activity together.</p>
<p>Self-hosting lets you choose where the runtime and its stored data live. External model providers and connected services still receive the information needed for requests you make through them.</p>
<p>Running your own mail domain requires DNS, TLS and delivery configuration. Backups, exports and tested recovery matter as much as where the server runs; a guided migration and recovery experience is still work to do.</p><p><a href="/install">Install Micro</a> · <a href="/developers">Build apps and connect assistants</a></p></section>`)

	action := `<a class="btn" href="/signup">Get started</a>`
	if _, account := auth.TrySession(r); account != nil {
		action = `<a class="btn" href="/home">Home</a>`
	}
	b.WriteString(`<div class="form-actions">` + action + `<a href="/pricing">View pricing</a>` + tor + `</div></div>`)
	app.Respond(w, r, app.Response{
		Title:       "About",
		Description: "A self-hosted personal space for mail, apps and assistants. Your domain, your server, your choice of tools.",
		HTML:        b.String(),
	})
}
