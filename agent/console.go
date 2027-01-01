package agent

import (
	"encoding/json"
	"fmt"
	"html"
	"mu/agent/brief"
	"mu/agent/hello"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/thread"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

// ConsoleHandler is the web front door. Nothing runs until a request is sent.
func ConsoleHandler(w http.ResponseWriter, r *http.Request) {
	consoleHandler(w, r)
}

// ChatsHandler gives the conversation list and composer a product route while
// keeping their records and implementation in Agent, Chat and Thread. The
// internal view selector remains an implementation detail for compatibility.
func ChatsHandler(w http.ResponseWriter, r *http.Request) {
	consoleHandler(w, r)
}

func consoleView(r *http.Request) string {
	switch r.URL.Path {
	case "/chats":
		return "chats"
	case "/chats/new":
		return "new-chat"
	default:
		return r.URL.Query().Get("view")
	}
}

func consoleHandler(w http.ResponseWriter, r *http.Request) {
	if profile(w, r) {
		return
	}
	chatPath := Path
	if r.URL.Query().Get("view") == "activity-status" {
		conversationActivityHandler(w, r)
		return
	}
	view := consoleView(r)
	if view == "root" {
		rootPanelHandler(w, r)
		return
	}
	if view == "new-chat" {
		newChatHandler(w, r)
		return
	}
	if r.Method == http.MethodPost {
		TitleHandler(w, r)
		return
	}
	if r.Method != http.MethodGet {
		app.MethodNotAllowed(w, r)
		return
	}
	auth.SetCSRFCookie(w, r)
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, acc := auth.TrySession(r)
	if view == "chats" {
		if acc == nil {
			app.RedirectToLogin(w, r)
			return
		}
		chatsPage(w, r, acc)
		return
	}
	initial := ""
	selected, agentName := "", "Micro"
	agentDescription := "A personal assistant"

	ref := r.URL.Query().Get("agent")
	if acc != nil && r.URL.Path == "/agent" && ref == "" && r.URL.Query().Get("session") == "" {
		selected = DefaultAgent(acc.ID)
	}
	if strings.HasPrefix(r.URL.Path, "/agent/") {
		ref = strings.TrimPrefix(r.URL.Path, "/agent/")
	}
	if ref != "" {
		if acc == nil {
			app.RedirectToLogin(w, r)
			return
		}
		var ok bool
		selected, ok = BySlug(acc.ID, ref)
		if !ok {
			app.NotFound(w, r, "Agent not found")
			return
		}
	}
	if r.URL.Path == "/" && ref != "" && r.URL.Query().Get("session") == "" && r.URL.Query().Get("continue") == "" {
		http.Redirect(w, r, chatPath(acc.ID, selected), http.StatusSeeOther)
		return
	}
	session := r.URL.Query().Get("session")
	if session == "" {
		session = r.URL.Query().Get("continue")
	}
	if session == "" && acc != nil && r.URL.Query().Get("new") != "1" {
		if recent := RecentConversation(acc.ID, selected); recent != nil {
			http.Redirect(w, r, chatPath(acc.ID, selected)+"?session="+url.QueryEscape(recent.ID), http.StatusSeeOther)
			return
		}
	}
	if session != "" {
		if acc == nil || thread.Get(acc.ID, session) == nil {
			http.Error(w, "Conversation not found", 404)
			return
		}
		if t := thread.Get(acc.ID, session); t.Imported || t.Client != thread.WebClient {
			http.Redirect(w, r, "/inbox?id="+url.QueryEscape(session), http.StatusSeeOther)
			return
		}
		selected = thread.Get(acc.ID, session).Agent
		if selected == DefaultPlatformAgent {
			selected = ""
		}
		target := chatPath(acc.ID, selected)
		if r.URL.Path != target {
			http.Redirect(w, r, target+"?session="+url.QueryEscape(session), http.StatusSeeOther)
			return
		}
		if t := thread.Get(acc.ID, session); strings.HasPrefix(t.Key, "checkin:") {
			if _, err := consolidateCheckin(acc.ID, t); err != nil {
				app.Log("agent", "consolidate checkin: %v", err)
			}
			markCheckinRead(acc.ID, t.ID)
		}
		thread.Visit(acc.ID, session)
		initial = conversationTurns(acc.ID, selected, session)
	}
	if acc != nil {
		if a := For(acc.ID, selected); a != nil {
			agentName = a.Name
			agentDescription = strings.TrimSpace(a.Description)
		} else if a := Platform(selected); a != nil {
			agentName = a.Name
			agentDescription = strings.TrimSpace(a.Description)
		}
	}
	if acc == nil {
		app.RedirectToLogin(w, r)
		return
	}

	state := "conversation"
	if session != "" {
		state += " is-active"
	}
	heading := ""
	if session != "" {
		heading = `<h1 class="assistant-thread-title"><button type="button" data-edit-thread title="Rename thread">` + html.EscapeString(thread.Get(acc.ID, session).Subject) + `</button></h1>`
	}
	hello.ClaimAccount(acc.ID)
	basePath := chatPath(acc.ID, selected)
	description := ""
	if agentDescription != "" {
		description = `<p>` + html.EscapeString(agentDescription) + `</p>`
	}
	body := consoleBody(acc.ID, selected, session, agentName, description, initial, heading, state, basePath, auth.CSRFToken(r))
	fmt.Fprint(w, app.ConsoleHTML(agentName, body, acc, r.URL.RequestURI()))
}

// conversationTurns renders the same saved messages on Home and in the full chat.
func conversationTurns(owner, selected, session string) string {
	var initial strings.Builder
	agentName := "Micro"
	if a := For(owner, selected); a != nil {
		agentName = a.Name
	} else if a := Platform(selected); a != nil {
		agentName = a.Name
	}
	messages := thread.Messages(owner, session, 100)
	delivered := map[string]bool{}
	for _, message := range messages {
		if strings.HasPrefix(message.Ref, "app-build:") {
			delivered[strings.TrimPrefix(message.Ref, "app-build:")] = true
		}
	}
	for _, message := range messages {
		results := message.Results[:0:0]
		for _, item := range message.Results {
			if item.Kind != "app-build" || !delivered[item.ID] {
				results = append(results, item)
			}
		}

		class := "answer"
		var content string
		if message.Role == thread.RolePerson {
			class = "request"
			content = html.EscapeString(message.Text)
		} else {
			content = app.RenderString(message.Text) + app.Results(results)
		}
		who := "You"
		if message.Role == thread.RoleAgent {
			who = agentName
		}
		content = `<div class="ib-from metadata-row"><span class="ib-who-l">` + html.EscapeString(who) + `</span><time class="ib-at" datetime="` + message.At.Format(time.RFC3339) + `" title="` + message.At.Format("2 Jan 2006, 15:04 MST") + `">` + html.EscapeString(app.TimeAgo(message.At)) + `</time></div><div class="message-body">` + content + `</div>`
		delivery := ""
		if strings.HasPrefix(message.Ref, "app-build:") || strings.HasPrefix(message.Ref, "task-result:") {
			delivery = ` data-delivery-id="` + html.EscapeString(message.Ref) + `"`
		}
		initial.WriteString(`<section class="turn"` + delivery + `><div class="` + class + `">` + content + `</div></section>`)
	}
	return initial.String()
}

// TitleHandler changes only the signed-in owner's web thread.
func TitleHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		app.MethodNotAllowed(w, r)
		return
	}
	_, acc := auth.TrySession(r)
	if acc == nil {
		http.Error(w, "Sign in required", http.StatusUnauthorized)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil || !auth.StrictCSRF(r) {
		http.Error(w, "Invalid request", http.StatusForbidden)
		return
	}
	title := strings.TrimSpace(r.PostForm.Get("title"))
	if r.PostForm.Get("action") != "rename-thread" || title == "" || utf8.RuneCountInString(title) > 160 {
		http.Error(w, "Enter a title of 1–160 characters", http.StatusBadRequest)
		return
	}
	if !thread.RetitleWeb(acc.ID, r.PostForm.Get("thread"), title) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(map[string]string{"title": title})
}

// HomeConversation accepts only the owner's personal Micro web conversations.
func HomeConversation(owner, id string) *thread.Thread {
	t := thread.Get(owner, id)
	if t == nil || t.Client != thread.WebClient || thread.IsHeld(*t) || (t.Agent != "" && t.Agent != DefaultPlatformAgent) {
		return nil
	}
	return t
}

// HomePrompt renders the canonical ongoing Micro conversation on Home.
func HomePrompt(owner string, t *thread.Thread, csrf string) string {
	session, initial, state := "", "", "conversation"
	if t != nil {
		session = t.ID
		thread.Visit(owner, session)
		initial = conversationTurns(owner, "", session)
		state += " is-active"
	}
	// Home is the canonical, ongoing Micro conversation. It deliberately has
	// no separate thread-title or "continue in chat" transition.
	return consoleBody(owner, "", session, "Micro", "", initial, "", state, Path(owner, ""), csrf)
}

// Prompt is the empty Home composer.
func Prompt(owner string) string {
	return HomePrompt(owner, nil, "")
}

func consoleBody(owner, selected, session, agentName, description, initial, heading, state, basePath string, csrf ...string) string {
	attached := ""
	if ref := thread.Attachment(owner, session); strings.HasPrefix(ref, "brief:") {
		if entry, ok := brief.Get(strings.TrimPrefix(ref, "brief:")); ok {
			attached = `<section class="record-card"><h2>Brief</h2><p>` + html.EscapeString(entry.Text) + `</p><a href="/brief?id=` + entry.ID() + `">Sources and details</a></section>`
		}
	}
	toolbar := `<div class="assistant-toolbar"><span class="assistant-name">` + html.EscapeString(agentName) + `</span><details class="action-menu"><summary class="mini-btn" aria-label="Chat actions">Actions</summary><div class="action-menu-items"><a class="menu-item" href="` + html.EscapeString(basePath) + `?new=1">New chat</a><a class="menu-item" href="/chats?agent=` + url.QueryEscape(SlugFor(owner, selected)) + `">` + html.EscapeString(agentName) + ` chats</a>`

	saved, token := false, ""
	if t := thread.Get(owner, session); t != nil {
		saved = t.Saved
	}
	if len(csrf) > 0 {
		token = csrf[0]
	}
	toolbar += app.ConversationSave(session, saved, token, basePath+"?session="+url.QueryEscape(session))
	toolbar += `<p class="action-menu-note">Chats are kept automatically.<br>Bookmarks appear in Inbox → Saved.</p></div></details></div>`
	if session != "" {
		attached += app.ConversationActivity("/agent?view=activity-status&thread=" + url.QueryEscape(session))
	}
	placeholder, button := "What do you need?", `<span aria-hidden="true">↑</span>`
	if selected == "" || selected == DefaultPlatformAgent {
		placeholder = "Ask Micro"
	}
	if t := thread.Get(owner, session); t != nil && strings.HasPrefix(t.Key, "checkin:") {
		first := true
		for _, message := range thread.Messages(owner, session, 100) {
			if message.Role == thread.RolePerson {
				first = false
				break
			}
		}
		if first {
			placeholder, button = "How's it going?", "Check in"
		}
	}

	prompt := `<div class="prompt-panel"><div class="prompt-welcome"><h1>` + html.EscapeString(agentName) + `</h1>` + description + `</div>` + commandForm(owner, selected, session, agentName, basePath, placeholder, button, false) + `</div>`
	if !app.AgentIsReady() {
		action := ""
		if account, err := auth.GetAccount(owner); err == nil && account.Admin {
			action = `<div class="form-actions"><a class="btn" href="/admin/config">Add a model provider</a></div>`
		}
		prompt = `<div class="prompt-panel" data-agent-unavailable><div class="notice"><h2>` + html.EscapeString(agentName) + ` is not configured yet</h2>` + description + `<p>No model is configured, so the agent cannot answer yet. Home, Inbox, apps and services still work without one.</p>` + action + `</div></div>`
	}

	return `<div class="assistant-workspace"><div class="` + state + `">` + toolbar + heading + attached + `<div id="responses" role="log" aria-label="Chat">` + initial + `</div>` + prompt + `</div></div>`
}

// RecentConversation resumes the owner's most recently visited web conversation
// for this agent. Replies in another thread do not displace a visited session.
func RecentConversation(owner, selected string) *thread.Thread {
	if selected == DefaultPlatformAgent {
		selected = ""
	}
	var recent *thread.Thread
	for _, th := range thread.List(owner, 0) {
		id := th.Agent
		if id == DefaultPlatformAgent {
			id = ""
		}
		if th.Root || th.Imported || th.Client != thread.WebClient || id != selected || (th.Visited.IsZero() && th.Seen.IsZero()) {
			continue
		}
		// Legacy threads have read state only until their first new visit.
		visited := th.Visited
		if visited.IsZero() {
			visited = th.Seen
		}
		previous := time.Time{}
		if recent != nil {
			previous = recent.Visited
			if previous.IsZero() {
				previous = recent.Seen
			}
		}
		if recent == nil || visited.After(previous) {
			copy := th
			recent = &copy
		}
	}
	return recent
}

// HomeComposer shares the root conversation and submission path but starts
// with an empty display. Opening Home never fetches conversation history.
func HomeComposer(owner string) string {
	if !app.AgentIsReady() {
		return `<button type="button" class="ask-home-trigger" data-ask-open aria-haspopup="dialog" aria-controls="micro-chat">Ask Micro…</button>`
	}
	selected, name, t := defaultConversation(owner)
	form := commandForm(owner, selected, t.ID, name, Path(owner, selected), "Ask "+name+"…", `<span aria-hidden="true">↑</span>`, true)
	return `<div class="conversation is-active home-ask">
 <div class="home-exchange"><div>
 <div id="responses" role="log" aria-label="Quick questions"></div>
 <div class="home-exchange-actions"><button type="button" data-ask-open aria-haspopup="dialog" aria-controls="micro-chat">Full chat</button><button type="button" data-dismiss-answer aria-label="Dismiss answer">×</button></div></div></div>` + form + `</div>`
}

func commandForm(owner, selected, session, agentName, basePath, placeholder, button string, inline bool) string {
	return `<form id="command-form" data-path="` + html.EscapeString(basePath) + `" data-account="` + html.EscapeString(owner) + `" data-thread="` + html.EscapeString(session) + `" data-pending="` + fmt.Sprint(!inline && session != "" && Pending(owner, session)) + `" data-agent="` + html.EscapeString(selected) + `" data-agent-name="` + html.EscapeString(agentName) + `"><label class="sr-only" for="command-input">Message</label><div class="composer"><textarea id="command-input" rows="1" maxlength="8000" placeholder="` + html.EscapeString(placeholder) + `" required></textarea><button id="send" type="submit" aria-label="Send message">` + button + `</button></div><p id="status" role="status"></p>` + `</form>`
}

// ProjectComposer uses a dedicated conversation, separate from the Home thread.
func ProjectComposer(owner, slug, name string) string {
	t := thread.Open(owner, thread.WebClient, "app:"+slug)
	if t == nil {
		return ""
	}
	path := Path(owner, "")
	form := commandForm(owner, "", t.ID, "Micro", path, "Ask about "+name+" or describe a change…", `<span aria-hidden="true">↑</span>`, true)
	return `<section class="record-card section-stack" data-home-prompt><div class="form-actions"><h2 class="grow">Project chat</h2><a href="` + html.EscapeString(path+"?session="+t.ID) + `">Full conversation</a></div><div class="conversation is-active home-ask"><div class="home-exchange"><div><div id="responses" role="log" aria-label="Project conversation"></div><div class="home-exchange-actions"><button type="button" data-dismiss-answer aria-label="Dismiss answer">×</button></div></div></div>` + form + `</div></section>`
}
