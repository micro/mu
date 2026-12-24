package agent

import (
	"fmt"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/thread"
	"net/http"
	"net/url"
	"strings"
)

const primaryThreadKey = "primary:micro"

func primaryConversation(owner string) *thread.Thread {
	return thread.Find(owner, thread.WebClient, primaryThreadKey)
}

func openPrimaryConversation(owner string) *thread.Thread {
	return thread.Open(owner, thread.WebClient, primaryThreadKey)
}

func primaryPanelHandler(w http.ResponseWriter, r *http.Request) {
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
	session, initial, state := "", "", "conversation"
	if t := primaryConversation(acc.ID); t != nil {
		session = t.ID
		thread.Visit(acc.ID, session)
		initial = conversationTurns(acc.ID, "", session)
		state += " is-active"
	}
	body := consoleBody(acc.ID, "", session, "Micro", "", initial, "", state, Path(acc.ID, ""), auth.CSRFToken(r))
	if session != "" {
		body = strings.Replace(body, app.ConversationActivity("/agent?view=activity-status&thread="+url.QueryEscape(session)), "", 1)
	}
	body = strings.Replace(body, `<form id="command-form"`, `<form id="command-form" data-primary="true"`, 1)
	fmt.Fprint(w, `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1,interactive-widget=resizes-content"><meta name="referrer" content="no-referrer"><base target="_top"><title>Ask Micro</title><link rel="stylesheet" href="/mu.css"><script defer src="/mu.js"></script></head><body class="command-page primary-conversation"><div class="page"><main>`+body+`</main></div></body></html>`)
}
