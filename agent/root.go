package agent

import (
	htmltemplate "html/template"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/thread"
	"net/http"
	"net/url"
	"strings"
)

var rootPanelTemplate = htmltemplate.Must(htmltemplate.New("root-panel").Parse(`<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1,interactive-widget=resizes-content"><meta name="referrer" content="no-referrer"><base target="_top"><title>Micro</title><link rel="stylesheet" href="/mu.css"><script defer src="/mu.js"></script><style>
:root,body.root-conversation{--page-bg:#fff;--text-primary:#171717;background:#fff;color:#171717}
.root-conversation .turn .message-body{font-size:1rem;line-height:1.6}
body.root-conversation .page,body.root-conversation main:has(.assistant-workspace){width:100%;max-width:none;margin:0}
body.root-conversation main:has(.assistant-workspace){padding:12px}
.root-conversation .assistant-workspace>.conversation,.root-conversation .prompt-panel{width:100%;max-width:none}
.root-conversation #responses{background:#fff;box-shadow:none;border:0;padding:0 0 12px}
.root-conversation #responses>.turn:last-child{min-height:0}
</style></head><body class="command-page root-conversation"><div class="page"><main>{{.}}</main></div></body></html>`))

func rootPanelHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		app.MethodNotAllowed(w, r)
		return
	}
	_, acc, err := auth.RequireSession(r)
	if err != nil {
		app.Unauthorized(w, r)
		return
	}
	auth.SetCSRFCookie(w, r)
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	root := thread.Root(acc.ID)
	session := root.ID
	thread.Visit(acc.ID, session)
	initial := conversationTurns(acc.ID, "", session)
	state := "conversation is-active"
	body := consoleBody(acc.ID, "", session, "Micro", "", initial, "", state, Path(acc.ID, ""), auth.CSRFToken(r))
	body = strings.Replace(body, app.ConversationActivity("/agent?view=activity-status&thread="+url.QueryEscape(session)), "", 1)
	body = strings.Replace(body, `<form id="command-form"`, `<form id="command-form" data-root="true"`, 1)
	body = strings.Replace(body, `placeholder="What do you need?"`, `placeholder="Message Micro"`, 1)
	if err := rootPanelTemplate.Execute(w, htmltemplate.HTML(body)); err != nil {
		app.Log("agent", "rendering root conversation panel: %v", err)
	}
}
