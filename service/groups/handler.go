package groups

import (
	"fmt"
	"html"
	"net/http"
	"sort"
	"strings"
	"time"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/group"
	"mu/internal/service"
)

func Handler(w http.ResponseWriter, r *http.Request) {
	_, acc, err := auth.RequireSession(r)
	if err != nil {
		app.RedirectToLogin(w, r)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	id := r.URL.Query().Get("id")
	notice := ""
	if r.Method == http.MethodPost {
		r.Body = http.MaxBytesReader(w, r.Body, 8192)
		if err := r.ParseForm(); err != nil {
			http.Error(w, "Invalid form", 400)
			return
		}
		if !auth.StrictCSRF(r) {
			app.Forbidden(w, r, "Invalid CSRF token")
			return
		}
		if err := auth.CheckPostRate(acc.ID); err != nil {
			http.Error(w, err.Error(), 429)
			return
		}
		id = r.PostFormValue("id")
		ctx := service.WithAccount(r.Context(), acc.ID)
		if r.PostFormValue("action") == "set_home" {
			var g group.Group
			g, err = group.Read(id, acc.ID)
			if err == nil && g.Encrypted {
				app.Error(w, r, http.StatusBadRequest, "This encrypted group cannot host web status updates.")
				return
			}
			if err == nil {
				err = auth.SetHomeGroup(acc.ID, id)
			}
			if err == nil {
				http.Redirect(w, r, "/home", http.StatusSeeOther)
				return
			}
		} else if r.PostFormValue("action") == "create" {
			var rsp GroupResponse
			err = (Server{}).Create(ctx, &CreateRequest{Description: r.PostFormValue("description"), Name: r.PostFormValue("name"), Encrypted: r.PostFormValue("encrypted") == "true"}, &rsp)
			if err == nil {
				id = rsp.Group.Id
			}
		} else {
			var rsp UpdateResponse
			err = (Server{}).Update(ctx, &UpdateRequest{Id: id, Action: r.PostFormValue("action"), Account: r.PostFormValue("account"), Value: r.PostFormValue("value")}, &rsp)
			if err == nil && !group.Member(id, acc.ID) {
				id = ""
			}
		}
		if err == nil {
			dest := "/groups"
			if id != "" {
				dest += "?id=" + id
				if r.PostFormValue("action") == "create" {
					dest += "&tab=members"
				}
				if r.PostFormValue("action") == "accept" {
					dest = "/chat?id=" + group.RoomPrefix + id
				}
				if r.PostFormValue("action") == "describe" {
					dest += "&tab=details"
				}
			}
			http.Redirect(w, r, dest, http.StatusSeeOther)
			return
		}
		notice = err.Error()
		if app.WantsJSON(r) {
			app.RespondError(w, http.StatusBadRequest, notice)
			return
		}
	} else if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	auth.SetCSRFCookie(w, r)
	csrf := auth.CSRFToken(r)
	if !app.WantsJSON(r) && ((r.Method == http.MethodGet && r.URL.Query().Get("new") == "1") || (r.Method == http.MethodPost && r.PostFormValue("action") == "create" && notice != "")) {
		editor := form(csrf, "", "create", "", `<label class="field-label">Group name<input name="name" required maxlength="100" placeholder="Family"></label><label>Description (optional)<textarea name="description" maxlength="1000" placeholder="What brings you together?"></textarea></label><section class="record-card"><h2>Chat privacy</h2><label class="field-label">Chat privacy<select name="encrypted"><option value="false">Web and XMPP chat</option><option value="true">End-to-end encrypted · XMPP clients only</option></select></label><p class="text-muted">Web chat uses an encrypted connection; Micro stores its messages. End-to-end encrypted groups require an XMPP client such as Conversations.</p></section><p class="text-muted">Next, invite people to join. Your personal messages stay private.</p><div class="form-actions"><button>Create group</button></div>`)
		if notice != "" {
			editor = app.Problem(notice) + editor
		}
		app.Respond(w, r, app.Response{Title: "New group", HTML: app.EditorPage("/home", "Home", editor)})
		return
	}
	var b strings.Builder
	b.WriteString(`<div class="page-stack">`)
	if notice != "" {
		b.WriteString(`<p role="alert" class="notice bad">` + html.EscapeString(notice) + `</p>`)
	}
	title := "Groups"
	if id != "" && group.Member(id, acc.ID) {
		g, e := group.Read(id, acc.ID)
		if e != nil {
			app.NotFound(w, r, "Group not found")
			return
		}
		if app.WantsJSON(r) {
			app.RespondJSON(w, map[string]any{"group": g, "chat": "/chat?id=" + group.RoomPrefix + g.ID})
			return
		}
		title = g.Name
		b.WriteString(`<div class="form-actions"><a href="/groups">All groups</a><a class="btn" href="/chat?id=` + group.RoomPrefix + g.ID + `">Open chat</a></div>`)
		if !g.Encrypted {
			b.WriteString(`<div class="form-actions"><a href="/home?space=` + html.EscapeString(g.ID) + `">Visit Home</a>`)
			if acc.HomeGroup != g.ID {
				b.WriteString(form(csrf, g.ID, "set_home", "", `<button type="submit">Use as my Home</button>`))
			}
			b.WriteString(`</div>`)
		}
		b.WriteString(`<p class="text-muted">A private space for this group. Members can read the shared chat history. Your personal notes and conversations stay private.</p>`)
		b.WriteString(`<section class="record-card"><h2>Members</h2><div class="collection-list">`)
		names := make([]string, 0, len(g.Members))
		for a := range g.Members {
			names = append(names, a)
		}
		sort.Strings(names)
		role := g.Members[acc.ID]
		for _, a := range names {
			b.WriteString(`<div class="collection-item"><div class="record-card"><div class="metadata-row"><a href="/@` + html.EscapeString(a) + `">@` + html.EscapeString(a) + `</a><span>` + g.Members[a] + `</span></div>`)
			if a != acc.ID && role == "owner" {
				options := ""
				for _, choice := range []struct{ value, label string }{{"member", "Member"}, {"admin", "Admin"}, {"owner", "Transfer ownership"}} {
					selected := ""
					if g.Members[a] == choice.value {
						selected = " selected"
					}
					options += `<option value="` + choice.value + `"` + selected + `>` + choice.label + `</option>`
				}
				b.WriteString(`<section class="record-card"><h3>Manage member</h3>` + form(csrf, g.ID, "role", a, `<label class="field-label">Role<select name="value">`+options+`</select></label><button>Save role</button>`) + `</section>`)
			}
			if a != g.Owner && (a == acc.ID || role == "owner" || (role == "admin" && g.Members[a] != "admin")) {
				label := "Remove"
				if a == acc.ID {
					label = "Leave group"
				}
				b.WriteString(form(csrf, g.ID, "remove", a, `<button class="btn-secondary">`+label+`</button>`))
			}
			b.WriteString(`</div></div>`)
		}
		b.WriteString(`</div></section>`)
		if role == "owner" || role == "admin" {
			b.WriteString(`<section class="record-card"><h2>Invite someone</h2><p>Use their Micro username. They must accept before they can read the group. Invitations expire after seven days.</p>`)
			b.WriteString(form(csrf, g.ID, "invite", "", `<label class="field-label">Username<input name="account" placeholder="username" required maxlength="100"></label><button>Invite</button>`))
			for _, inv := range g.Invitations {
				if time.Now().Before(inv.Expires) {
					b.WriteString(form(csrf, g.ID, "remove", inv.Account, `<span>@`+html.EscapeString(inv.Account)+` · Invited</span><button class="btn-secondary">Cancel invitation</button>`))
				}
			}
			b.WriteString(`</section><div class="form-actions"><a class="btn" href="/groups?id=` + g.ID + `&tab=settings">Group settings</a></div>`)
		}
	} else {
		if id != "" && notice == "" {
			app.NotFound(w, r, "Group not found")
			return
		}
		gs, pending, e := group.List(acc.ID)
		if e != nil {
			http.Error(w, "Groups are temporarily unavailable", 503)
			return
		}
		if app.WantsJSON(r) {
			app.RespondJSON(w, map[string]any{"groups": gs, "invitations": pending})
			return
		}
		b.WriteString(app.CollectionControls("", app.ActionLink("/groups?new=1", "New group"), ""))
		if len(pending) > 0 {
			b.WriteString(`<section class="record-card"><h2>Invitations</h2>`)
			for _, inv := range pending {
				b.WriteString(`<div class="record-card"><h3>` + html.EscapeString(inv.Name) + `</h3><p>Invited by @` + html.EscapeString(inv.InvitedBy) + `</p><div class="form-actions">`)
				b.WriteString(form(csrf, inv.ID, "accept", "", `<button>Accept</button>`) + form(csrf, inv.ID, "decline", "", `<button class="btn-secondary">Decline</button>`) + `</div></div>`)
			}
			b.WriteString(`</section>`)
		}
		b.WriteString(`<section><div class="collection-list">`)
		for _, g := range gs {
			fmt.Fprintf(&b, `<a class="collection-item" href="/groups?id=%s"><span class="collection-title">%s</span><span class="collection-preview">%d members · %s</span></a>`, g.ID, html.EscapeString(g.Name), len(g.Members), html.EscapeString(g.Description))
		}
		if len(gs) == 0 {
			b.WriteString(`<p>No groups yet. Create one for your family, friends or community.</p>`)
		}
		b.WriteString(`</div></section>`)
	}
	b.WriteString(`</div>`)
	app.Respond(w, r, app.Response{Title: title, Description: "Private groups and shared conversations", HTML: b.String()})
}

func form(csrf, id, action, account, body string) string {
	fields := app.CSRFField(csrf) + `<input type="hidden" name="id" value="` + html.EscapeString(id) + `"><input type="hidden" name="action" value="` + action + `">`
	if account != "" {
		fields += `<input type="hidden" name="account" value="` + html.EscapeString(account) + `">`
	}
	class := "form-inline"
	if action == "create" {
		class = "form record-editor"
	}
	return `<form method="POST" action="/groups" class="` + class + `">` + fields + body + `</form>`
}
