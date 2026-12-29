package app

import (
	"html"
	"mu/internal/auth"
	"mu/internal/service"
	"net/url"
	"strings"
)

// PublicHub uses the same tabs as the authenticated workspace. Discovery
// destinations remain accessible by their URLs; Home only promotes daily use.
func PublicHub(active, content string) string {
	heading := ""
	if active == "Home" {
		heading = `<div class="text-center"><h1 id="guest-home-title">Micro</h1><p class="text-muted">Your personal AI workspace</p></div>`
	}
	return `<div class="public-app-hub">` + heading + ViewNavigation("Public Home", active, []ViewLink{
		{Key: "Home", Label: "Home", URL: "/"},
		{Key: "Apps", Label: "Apps", URL: "/apps"},
		{Key: "Kids", Label: "Kids", URL: "/?view=kids"},
	}, false) + content + `</div>`
}

// ConsoleHTML is the single sparse shell, also used by authentication and legal pages.
func ConsoleHTML(title, body string, acc *auth.Account, returnTo ...string) string {
	return shellHTML(title, body, acc, returnTo...)
}

func shellHTML(title, body string, acc *auth.Account, returnTo ...string) string {
	login := "/login"
	if len(returnTo) > 0 && strings.HasPrefix(returnTo[0], "/") && !strings.HasPrefix(returnTo[0], "//") {
		login += "?redirect=" + url.QueryEscape(returnTo[0])
	}
	here := ""
	if len(returnTo) > 0 {
		here = returnTo[0]
	}
	links := `<a href="/signup">Signup</a><a href="` + html.EscapeString(login) + `">Login</a>`
	if acc != nil {
		links = `<details class="account-menu"><summary aria-label="Account menu" title="` + html.EscapeString(acc.ID) + `">` + Avatar(acc) + `</summary><div class="account-menu-links">` +
			menuLink("/account", "Account", "M4 6h16M4 12h16M4 18h16M8 4v4M16 10v4M10 16v4") +
			menuLink("/@"+acc.ID, "Profile", "M16 8a4 4 0 1 1-8 0 4 4 0 0 1 8 0ZM4 21v-2a8 5 0 0 1 16 0v2")
		if acc.Admin {
			links += menuLink("/admin", "Admin", "M12 2 4 5v6c0 5 4 9 8 11 4-2 8-6 8-11V5ZM8 11l3 3 5-5")
		}
		links += menuLink("/logout", "Logout", "M10 3H4v18h6M10 12h11m-5-5 5 5-5 5") + `</div></details>`
	}
	navigation := ""

	if acc != nil {
		navigation = runtimeNavigation(here, acc.Admin)
	}

	if title != "Micro" {
		title += " | Micro"
	}
	pageClass := "document-page"
	if title == "Micro" || (strings.Contains(body, `class="assistant-workspace"`) && !strings.Contains(body, `data-home-overview`) && !strings.Contains(body, `data-home-workspace`)) {
		pageClass = "command-page"
	}
	if title == "Log in | Micro" || title == "Sign up | Micro" {
		pageClass = "auth-page"
	}
	if strings.Contains(body, `class="landing-introduction"`) {
		pageClass = "document-page landing-page"
	}
	publicAppHub := strings.Contains(body, `class="public-app-hub"`)

	if acc != nil {
		pageClass += " signed-in"
	}
	footer := ""
	publicPage := false
	if len(returnTo) > 0 {
		switch strings.SplitN(returnTo[0], "?", 2)[0] {
		case "/", "/download", "/download/android", "/about", "/contact", "/pricing", "/privacy", "/status", "/blog", "/blog/post", "/connect", "/api", "/tools", "/developers", "/x402", "/account/clients", "/account/tokens", "/mcp":
			publicPage = true
		}
	}
	if (publicPage && !publicAppHub) || strings.Contains(body, `class="landing-introduction"`) {
		pageClass += " public-page"
	}
	// Public discovery and instance reference pages share the same footer.
	// Workspace screens remain uncluttered.
	if acc == nil || publicPage {
		footer = `<footer aria-label="Site information">` + strings.ReplaceAll(FooterLinks(), " · ", "") + `</footer>`
	}
	brandPath := "/"
	recent := ""
	assistant := ""
	askTrigger := ""
	if acc != nil {
		recent = RecentContext(acc.ID)
		askTrigger = `<button type="button" class="ask-trigger" data-ask-open aria-haspopup="dialog" aria-controls="micro-chat" aria-expanded="false" title="Ask Micro" aria-label="Ask Micro">` + lineIcon("M16 12a4 4 0 1 1-8 0 4 4 0 1 1 8 0M16 8v5.5c0 4.5 6 3.5 6-1.5a10 10 0 1 0-5 8.66") + `</button>`
		assistant = `<style>
.ask-trigger,.ask-panel-header button{display:inline-flex;align-items:center;justify-content:center;width:44px;height:44px;padding:0;border:0;background:transparent;color:inherit;box-shadow:none}
.ask-trigger,.ask-trigger:hover{background:transparent;color:inherit;border-radius:50%;-webkit-tap-highlight-color:transparent}
dialog.ask-panel{position:fixed;inset:var(--chat-top,52px) 0 auto auto;padding:0;margin:0;width:min(480px,60vw);height:calc(var(--workspace-height,100dvh) - var(--chat-top,52px) - var(--chat-bottom,0px));max-width:none;max-height:none;box-sizing:border-box;color:inherit;border:0;border-left:1px solid var(--border);border-radius:0;box-shadow:-6px 0 20px rgb(0 0 0 / 6%)}
.ask-panel-header button[data-room-toggle]{width:auto;margin-inline:auto 4px;font-size:.875rem;padding-inline:8px;color:var(--text-muted)}
.ask-panel .ask-panel-header{padding:0 4px 0 var(--space-4)}
body:has(dialog.ask-panel[open])>.page>header{position:sticky;top:0;z-index:31;background:var(--surface-raised)}
@media(max-width:700px){
 dialog.ask-panel{width:100%;border:0;box-shadow:none}
 html:has(dialog.ask-panel[open]){overflow:hidden}
 body:has(dialog.ask-panel[open])>.runtime-navigation{bottom:calc(100dvh - var(--workspace-height,100dvh))}
}
</style><dialog id="micro-chat" class="ask-panel" data-ask-panel aria-labelledby="micro-title" hidden><div class="ask-panel-header"><strong id="micro-title">Micro</strong><button type="button" data-ask-close aria-label="Close conversation">` + lineIcon("M6 6l12 12M18 6L6 18") + `</button></div><iframe data-ask-frame title="Micro conversation"></iframe></dialog>`
	}
	return `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1, interactive-widget=resizes-content, viewport-fit=cover"><meta name="apple-mobile-web-app-title" content="Micro"><meta name="application-name" content="Micro"><link rel="manifest" href="/manifest.webmanifest"><meta name="referrer" content="no-referrer"><title>` + html.EscapeString(title) + `</title><link rel="icon" href="/favicon.ico"><link rel="stylesheet" href="/mu.css?v=` + stylesVersion + `"><script defer src="/mu.js?v=` + scriptsVersion + `"></script><link rel="apple-touch-icon" href="/icon-192.png"><meta name="theme-color" content="#ffffff"></head><body class="` + pageClass + `">` + recent + navigation + `<div class="page"><header>` + askTrigger + `<a href="` + brandPath + `" class="brand" aria-label="Micro home">Mu</a><nav class="desktop-navigation" aria-label="Navigation">` + links + `</nav></header><main>` + body + `</main></div>` + assistant + footer + `</body></html>`
}

func lineIcon(shape string) string {
	return `<svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="` + shape + `"/></svg>`
}

func menuLink(path, label, shape string) string {
	return `<a href="` + html.EscapeString(path) + `">` + lineIcon(shape) + html.EscapeString(label) + `</a>`
}

const servicesShape = `M4 5h16v5H4zM4 14h16v5H4zM7 7h1M7 16h1`
const studioShape = `M4 20h4L21 7l-4-4L4 16v4ZM14 6l4 4M12 20h9`

func activeDestination(here string) string {
	path := strings.SplitN(here, "?", 2)[0]
	u, err := url.Parse(here)
	active := ""
	switch {
	case path == "/home" || strings.HasPrefix(path, "/home/"):
		active = "Home"
	case path == "/inbox" || strings.HasPrefix(path, "/inbox/"):
		active = "Inbox"
	case path == "/" && err == nil && (u.Query().Has("session") || u.Query().Has("continue") || u.Query().Has("agent")):
		active = "Agents"
	case path == "/chats" && err == nil && u.Query().Has("agent"):
		active = "Agents"
	case path == "/chats" || path == "/chats/new" || path == "/chat" || path == "/mail" || path == "/notify":
		active = "Inbox"
	case path == "/agent" && err == nil && (u.Query().Get("view") == "new-chat" || (u.Query().Get("view") == "chats" && !u.Query().Has("agent"))):
		active = "Inbox"
	case path == "/agent/new":
		active = "Studio"
	case path == "/agents" || path == "/agent" || strings.HasPrefix(path, "/agent/"):
		active = "Agents"
	case path == "/work" || strings.HasPrefix(path, "/work/") || path == "/tasks" || strings.HasPrefix(path, "/tasks/"):
		active = "Work"
	case path == "/studio" || strings.HasPrefix(path, "/apps/builds/") || path == "/apps/generate":
		active = "Studio"
	case path == "/apps" || strings.HasPrefix(path, "/apps/"):
		active = "Services"
	case path == "/contacts" || strings.HasPrefix(path, "/contacts/") || path == "/groups":
		active = "Services"
	case path == "/services" || strings.HasPrefix(path, "/services/") || path == "/tools":
		active = "Services"
	default:
		for _, spec := range service.Specs() {
			if spec.Page != "" && (path == spec.Page || strings.HasPrefix(path, spec.Page+"/")) {
				active = "Services"
				break
			}
		}
	}
	return active
}

const workShape = "M3 6h18v15H3zM8 6V3h8v3M3 12h18M10 12v2h4v-2"

// The primary destinations and More menu are projections of one ordered
// list. The route owner supplies the page, the shell owns placement.
type destination struct {
	path, label, shape string
	more               bool
}

var workspaceDestinations = []destination{
	{"/home", "Home", `M3 10 12 3l9 7M5 9v12h5v-7h4v7h5V9`, false},
	{"/inbox", "Inbox", `M4 4h16l2 11v5H2v-5L4 4ZM2 15h6l2 3h4l2-3h6`, false},
	{"/work", "Work", workShape, false},
	{"/studio", "Studio", studioShape, false},
	{"/agents", "Agents", `M12 3v3M5 7h14v12H5zM2 11v4M22 11v4M9 12h.01M15 12h.01M9 16h6`, true},
	{"/services", "Services", servicesShape, true},
}

func runtimeNavigation(here string, admin bool) string {
	active := activeDestination(here)
	var b, more strings.Builder
	moreCurrent := ""
	if admin {
		current := ""
		if here == "/admin" || strings.HasPrefix(here, "/admin/") || strings.HasPrefix(here, "/admin?") {
			current = ` aria-current="page"`
			moreCurrent = ` data-current="true"`
		}
		more.WriteString(`<a href="/admin"` + current + `>` + lineIcon("M12 2 4 5v6c0 5 4 9 8 11 4-2 8-6 8-11V5ZM8 11l3 3 5-5") + "Admin</a>")
	}
	b.WriteString(`<nav class="runtime-navigation" aria-label="Main navigation">`)
	for _, item := range workspaceDestinations {
		current := ""
		if active == item.label {
			current = ` aria-current="page"`
		}

		desktop := ""
		if item.more {
			if current != "" {
				moreCurrent = ` data-current="true"`
			}
			more.WriteString(`<a href="` + item.path + `"` + current + `>` + lineIcon(item.shape) + item.label + `</a>`)
			desktop = ` class="runtime-desktop"`
		}
		b.WriteString(`<a href="` + item.path + `"` + current + desktop + `>` + lineIcon(item.shape) + `<span>` + item.label + `</span></a>`)
	}
	b.WriteString(`<details class="runtime-more"` + moreCurrent + `><summary aria-label="More destinations">` + lineIcon("M4 6h16M4 12h16M4 18h16") + `<span>More</span></summary><div class="runtime-more-links">` + more.String() + `</div></details></nav>`)
	return b.String()
}
