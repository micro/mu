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
<p>Micro brings your assistant, apps and everyday tools together. Mu is the software behind it: a personal server you can use here or run yourself.</p>
<p>Home is a place to open your apps, return to a conversation or ask Micro for help. Your inbox, files, notes and reminders stay part of the same system.</p></section>
<section class="record-card"><h2>Apps for what you need</h2>
<p>An app gives a task its own interface: a maths game, a writing exercise, a notebook or a video playlist. Open it directly, return to it from Home, or share it with someone else.</p>
<p>You can ask Micro to create an app from a description and then refine it. Apps can keep their own data and use the services available on your server. App creation is still developing; generated apps need to be tried and checked.</p></section>
<section class="record-card"><h2>An assistant alongside your apps</h2>
<p>Micro can answer questions, find information, work with your notes and tasks, and help you plan. Conversations are useful when you need to explain something; apps provide controls and activities you can use directly.</p>
<p>Agents and apps use the same underlying services for things such as search, video, files and reminders.</p></section>
<section class="record-card"><h2>Run it yourself</h2>
<p>Mu is an open runtime for personal assistants. It brings apps, agents, services and an inbox into one system, with APIs for other clients and integrations.</p>
<p><a href="/developers">Explore development and self-hosting</a></p></section>`)

	b.WriteString(`<div class="form-actions"><a class="btn" href="/home">Open Micro</a><a href="/pricing">View pricing</a></div></div>`)
	app.Respond(w, r, app.Response{
		Title:       "About",
		Description: "Micro brings apps, an assistant and services together on Mu, a personal server.",
		HTML:        b.String(),
	})
}
