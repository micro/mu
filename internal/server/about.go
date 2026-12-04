package server

// What Micro does and the software behind it.
//
// Micro is the person-facing assistant. Mu is the runtime underneath it.
// Keeping that distinction here matters because this is the one explanatory
// page a stranger may read before using the product.

import (
	"net/http"
	"strings"

	"mu/internal/app"
)

func AboutHandler(w http.ResponseWriter, r *http.Request) {
	var b strings.Builder
	b.WriteString(app.Column())
	b.WriteString(`<section class="record-card"><h2>Your personal space</h2>
<p>Apps, conversations and an assistant, together in one place. Open a learning game, keep a shopping list, return to a conversation or ask Micro for help.</p>
<p>Mu is the software that runs this space. Micro is its general-purpose assistant. You can use the hosted service here or run Mu on your own server and access it from your phone, tablet or computer.</p></section>
<section class="record-card"><h2>Personal computing, from anywhere</h2>
<p>A personal computer gave your apps and files a home. The cloud made them accessible from anywhere, but scattered them across separate services. An assistant can help you work with them, provided it has access to the tools and information you choose.</p>
<p>Mu brings those pieces together. The aim is a personal system you can run and shape yourself: a workspace when you want to do something directly, and an assistant when you want help.</p></section>
<section class="record-card"><h2>Use it yourself. Share what you choose.</h2>
<p>Apps give everyday tasks their own interface: a maths game for your child, a video playlist or a notebook. Share a public app by link so someone else can open it without signing up. Your private conversations and account stay separate.</p>
<p>Generate an app from a description, bring one you made with another assistant, or adapt an app from the <a href="https://github.com/micro/xyz">open apps repository</a>. Try generated apps before sharing them. Apps can use the server’s services, subject to the visitor’s permissions.</p></section>
<section class="record-card"><h2>A server you control</h2>
<p>Mu is an open runtime for personal assistants. Apps provide interfaces, services provide capabilities such as search, files and video, and agents use permitted services to help with requests. Home and Inbox bring your activity together.</p>
<p>Self-hosting lets you choose where the runtime and its stored data live. External model providers and connected services still receive the information needed for requests you make through them.</p>
<p><a href="/developers">Build apps, connect assistants or run your own server</a></p></section>`)

	b.WriteString(`<div class="form-actions"><a class="btn" href="/home">Open Micro</a><a href="/pricing">View pricing</a></div></div>`)
	app.Respond(w, r, app.Response{
		Title:       "About",
		Description: "Apps, conversations and an assistant in one personal space. Use Micro here or run Mu yourself.",
		HTML:        b.String(),
	})
}
