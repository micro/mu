package admin

import (
	"fmt"
	"html"
	"mu/x402/billing"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"mu/internal/app"
	"mu/internal/auth"
)

// Handler shows the admin page with user management
func Handler(w http.ResponseWriter, r *http.Request) {
	// Check if user is admin
	_, _, err := auth.RequireAdmin(r)
	if err != nil {
		app.Forbidden(w, r, "Admin access required")
		return
	}

	content := `<nav aria-label="Admin" class="section-stack">

<section class="record-card section-stack"><h2>Users</h2>
		<a class="section-link" href="/admin/users">Users</a>
		<a class="section-link" href="/apps/-/updates">Apps</a>
</section>
<section class="record-card section-stack"><h2>Operations</h2>
		<a class="section-link" href="/admin/activity">Activity</a>
		<a class="section-link" href="/admin/alerts">Alerts` + alertBadge() + `</a>
		<a class="section-link" href="/admin/status">Status</a>
		<a class="section-link" href="/admin/errors">Errors</a>
		<a class="section-link" href="/admin/log">Logs</a>
		<a class="section-link" href="/admin/backup">Backups</a>
</section>
<section class="record-card section-stack"><h2>Moderation</h2>
		<a class="section-link" href="/admin/flagged">Modbot</a>
		<a class="section-link" href="/admin/spam">Spam</a>
</section>
<section class="record-card section-stack"><h2>Configuration</h2>
		<a class="section-link" href="/admin/config">Config</a>
		<a class="section-link" href="/admin/server">Server</a>
		<a class="section-link" href="/admin/mail">Mail</a>
		<a class="section-link" href="/admin/oauth">OAuth</a>
</section>
<section class="record-card section-stack"><h2>Billing and usage</h2>
		<a class="section-link" href="/admin/traffic">Usage</a>
		<a class="section-link" href="/admin/x402">x402</a>
</section>
	</nav>`

	app.Respond(w, r, app.Response{Title: "Admin", Description: "Admin Dashboard", HTML: content})
}

// alertBadge puts the number of outstanding alerts beside Alerts, so that
// something serious is visible from the one page an admin actually opens.
//
// An alert that only exists in a log nobody has scrolled to is the same as no
// alert at all — which is what three of them were, written as the word CRITICAL
// at the front of an ordinary line.
func alertBadge() string {
	n := app.AlertCount()
	if n == 0 {
		return ""
	}
	return fmt.Sprintf(` <span class="count row-danger">%d</span>`, n)
}

// balanceCell separates prepaid funds from the non-transferable signup allowance.
func balanceCell(userID string) string {
	label := fmt.Sprintf("%d prepaid", billing.Balance(userID))
	if signup := billing.SignupRemaining(userID); signup > 0 {
		label += fmt.Sprintf(" · %d signup", signup)
	}
	return `<span class="text-sm">` + label + `</span>`
}

// UsersHandler shows and manages users with tabs: All, Banned, New.
func UsersHandler(w http.ResponseWriter, r *http.Request) {
	_, acc, err := auth.RequireAdmin(r)
	if err != nil {
		app.Forbidden(w, r, "Admin access required")
		return
	}
	view := r.URL.Query()
	view.Set("size", userPageChoice(r))
	r.URL.RawQuery = view.Encode()
	query := ""
	if r.Method == http.MethodPost && r.FormValue("action") == "search" {
		if !auth.StrictCSRF(r) {
			app.Forbidden(w, r, "Invalid token")
			return
		}
		query = strings.TrimSpace(r.PostFormValue("q"))
	}
	if r.Method == "POST" && r.FormValue("action") != "search" {
		r.ParseForm()
		action := r.FormValue("action")
		userID := r.FormValue("user_id")
		if userID == "" {
			app.BadRequest(w, r, "User ID required")
			return
		}
		if userID == auth.OperatorID {
			app.Forbidden(w, r, "The built-in operator account cannot be changed or deleted")
			return
		}
		switch action {
		case "toggle_admin":
			if u, err := auth.GetAccount(userID); err == nil {
				u.Admin = !u.Admin
				auth.UpdateAccount(u)
			}
		// Marking an account as a program rather than a person. It decides two
		// things: an agent account is recorded but not charged (the instance is
		// acting for itself, so there is nobody else to bill), and anything that
		// would write to a human — a password reset, a verification mail —
		// knows not to. Admin-only, which is what keeps "I am an agent" from
		// being a caller's own claim to be free.
		case "toggle_agent":
			if u, err := auth.GetAccount(userID); err == nil {
				u.Agent = !u.Agent
				auth.UpdateAccount(u)
			}
		case "delete":
			if userID != acc.ID {
				if err := billing.EndSubscription(r.Context(), userID); err != nil {
					app.BadRequest(w, r, "Cancel billing before deleting this account: "+err.Error())
					return
				}
				if err := auth.DeleteAccount(userID); err != nil {
					app.BadRequest(w, r, "Cannot delete this account: "+err.Error())
					return
				}
			}
		case "ban":
			auth.BanAccount(userID)
		case "unban":
			auth.UnbanAccount(userID)
		case "approve":
			auth.ApproveAccount(userID)

		// Crediting an account by hand.
		//
		// It existed only as a console command — `credit <user> <amount>` at
		// /admin/console — which is to say it existed for somebody who already
		// knew it was there. An operator looking at a list of users, wanting to
		// comp one of them, found buttons for banning and approving and nothing
		// about money, and reasonably concluded the product could not do it.
		//
		// The same call the console makes, so there is one way credits are
		// granted and one operation in the ledger to look for afterwards.
		case "credit":
			var amount int
			fmt.Sscanf(strings.TrimSpace(r.FormValue("amount")), "%d", &amount)
			if amount > 0 {
				if u, err := auth.GetAccount(userID); err == nil {
					if err := billing.AddCredits(u.ID, amount, "admin_grant", map[string]interface{}{
						"by": acc.ID,
					}); err != nil {
						app.Log("admin", "granting %d to %s: %v", amount, u.ID, err)
					} else {
						app.Log("admin", "%s granted %d credits to %s", acc.ID, amount, u.ID)
					}
				}
			}
		}
		tab := r.FormValue("tab")
		redir := "/admin/users?size=" + userPageChoice(r)
		if tab != "" {
			redir += "&tab=" + tab
		}
		http.Redirect(w, r, redir, http.StatusSeeOther)
		return
	}
	if app.WantsJSON(r) {
		users := auth.AllAccounts()
		sort.Slice(users, func(i, j int) bool { return users[i].Created.After(users[j].Created) })
		tab := r.URL.Query().Get("tab")
		if tab == "" {
			tab = "all"
		}
		var filtered []*auth.Account
		for _, u := range users {
			if !matchesUser(u, query) {
				continue
			}
			switch tab {
			case "banned":
				if u.Banned {
					filtered = append(filtered, u)
				}
			case "new":
				if time.Since(u.Created) < 24*time.Hour {
					filtered = append(filtered, u)
				}
			default:
				filtered = append(filtered, u)
			}
		}
		page := app.Paginate(r, len(filtered), userPageSize(r, len(filtered)))
		rows := make([]map[string]any, 0, page.To-page.From)
		for _, u := range filtered[page.From:page.To] {
			rows = append(rows, map[string]any{"id": u.ID, "name": u.Name, "created": u.Created, "admin": u.Admin, "agent": u.Agent, "banned": u.Banned, "approved": u.Approved, "verified": u.EmailVerified, "balance": billing.Balance(u.ID), "signup_remaining": billing.SignupRemaining(u.ID), "self": u.ID == acc.ID})
		}
		app.RespondJSON(w, map[string]any{"items": rows, "page": page.Page, "total": len(filtered), "page_size": userPageSize(r, len(filtered)), "tab": tab})

		return
	}
	users := auth.AllAccounts()
	sort.Slice(users, func(i, j int) bool { return users[i].Created.After(users[j].Created) })
	tab := r.URL.Query().Get("tab")
	if tab != "banned" && tab != "new" {
		tab = "all"
	}
	var sb strings.Builder
	// Invites are on this page rather than in the dashboard list, because the
	// question "who is here" and the question "who should be" are the same
	// errand, and an operator looking at a list of accounts is one click from
	// wanting to add one. It kept its own nav entry only because it had its own
	// handler.
	// No <h2>Users</h2>. The page shell already draws the title as an h1, and
	// this page said "Admin" up there and "Users" directly under it — the same
	// heading twice, one of them wrong. Every admin page did it.

	var views []app.ViewLink
	for _, t := range []struct{ id, label string }{{"all", "All"}, {"banned", "Banned"}, {"new", "New (24h)"}} {
		views = append(views, app.ViewLink{Key: t.id, Label: t.label, URL: "/admin/users?tab=" + t.id + "&size=" + userPageChoice(r)})
	}
	sb.WriteString(`<div class="collection-toolbar">` + app.ViewNavigation("User filters", tab, views, true) + `<a href="/admin/invite">Invites` + pendingInvites() + `</a></div>`)

	sb.WriteString(userSearchForm(r, tab, query, 1, "Search"))
	var filtered []*auth.Account
	for _, u := range users {
		if !matchesUser(u, query) {
			continue
		}
		switch tab {
		case "banned":
			if u.Banned {
				filtered = append(filtered, u)
			}
		case "new":
			if time.Since(u.Created) < 24*time.Hour {
				filtered = append(filtered, u)
			}
		default:
			filtered = append(filtered, u)
		}
	}
	sb.WriteString(fmt.Sprintf(`<p class="text-muted text-sm">%d users</p>`, len(filtered)))
	page := app.Paginate(r, len(filtered), userPageSize(r, len(filtered)))
	sb.WriteString(`<div class="collection-list">`)
	if len(filtered) == 0 {
		sb.WriteString(`<p class="text-muted">No users in this view.</p>`)
	}
	for _, u := range filtered[page.From:page.To] {
		created := "Unknown"
		if !u.Created.IsZero() {
			created = u.Created.Format("2 Jan 2006")
		}
		var badges []string
		if u.Admin {
			badges = append(badges, `<span class="count-badge">admin</span>`)
		}
		if u.Agent {
			badges = append(badges, `<span class="count-badge quiet">agent</span>`)
		}
		if u.Banned {
			badges = append(badges, `<span class="count-badge">Banned</span>`)
		}
		if u.Approved {
			badges = append(badges, `<span class="count-badge info">Trusted</span>`)
		}
		statusHTML := `<span class="badge-row">` + strings.Join(badges, " ") + `</span>`
		if len(badges) == 0 {
			statusHTML = `<span class="text-muted">Unverified</span>`
			if u.EmailVerified {
				statusHTML = `<span class="count-badge info">Verified</span>`
			}
		}
		var actions []string
		agentLabel, agentTitle := "Mark agent", "Mark as a program: recorded, not charged"
		if u.Agent {
			agentLabel, agentTitle = "Mark human", "Mark as a person: charged like any other account"
		}
		actions = append(actions, fmt.Sprintf(`<form method="POST" class="form-action"><input type="hidden" name="action" value="toggle_agent"><input type="hidden" name="user_id" value="%s"><input type="hidden" name="tab" value="%s"><button type="submit" title="%s" class="mini-btn">%s</button></form>`,
			u.ID, tab, agentTitle, agentLabel))
		if u.ID != acc.ID {
			if !u.Approved && !u.Admin && !u.Banned && !u.System {
				actions = append(actions, fmt.Sprintf(`<form method="POST" class="form-action" data-confirm="Mark this account as trusted? This removes posting limits. They can post and send mail without verifying an email address."><input type="hidden" name="action" value="approve"><input type="hidden" name="user_id" value="%s"><input type="hidden" name="tab" value="%s"><button type="submit" class="mini-btn good">Mark as trusted</button></form>`, u.ID, tab))
			}
			if u.Banned {
				actions = append(actions, fmt.Sprintf(`<form method="POST" class="form-action"><input type="hidden" name="action" value="unban"><input type="hidden" name="user_id" value="%s"><input type="hidden" name="tab" value="%s"><button type="submit" class="mini-btn good">Unban</button></form>`, u.ID, tab))
			} else {
				actions = append(actions, fmt.Sprintf(`<form method="POST" class="form-action"><input type="hidden" name="action" value="ban"><input type="hidden" name="user_id" value="%s"><input type="hidden" name="tab" value="%s"><button type="submit" class="mini-btn danger" onclick="return confirm('Ban %s?')">Ban</button></form>`, u.ID, tab, u.ID))
			}
			actions = append(actions, fmt.Sprintf(`<form method="POST" class="form-action" onsubmit="return confirm('Delete %s?')"><input type="hidden" name="action" value="delete"><input type="hidden" name="user_id" value="%s"><input type="hidden" name="tab" value="%s"><button type="submit" class="mini-btn danger">Delete</button></form>`, u.ID, u.ID, tab))
		}
		credit := fmt.Sprintf(
			`<form method="POST" class="form-action inline-row amount-action">`+
				`<input type="hidden" name="action" value="credit">`+
				`<input type="hidden" name="user_id" value="%s">`+
				`<input type="hidden" name="tab" value="%s">`+
				`<input name="amount" inputmode="numeric" pattern="[0-9]*" placeholder="Amount" required `+
				`class="compact-number" aria-label="Credits to add">`+
				`<button type="submit" title="Top up this account" `+
				`class="mini-btn info">Add credits</button></form>`,
			u.ID, tab)

		actionsHTML := `<div class="user-credit"><div><strong>Credits</strong> ` + balanceCell(u.ID) + `</div>` + credit + `</div><div class="action-grid">` + strings.Join(actions, "") + `</div>`
		actionsHTML = strings.ReplaceAll(actionsHTML, `<input type="hidden" name="action"`, `<input type="hidden" name="size" value="`+userPageChoice(r)+`">`+app.CSRFField(auth.CSRFToken(r))+`<input type="hidden" name="action"`)
		email := "No email address"
		if u.Email != "" {
			email = html.EscapeString(u.Email) + " · Unverified"
			if u.EmailVerified {
				email = html.EscapeString(u.Email) + " · Verified"
				if !u.EmailVerifiedAt.IsZero() {
					email += " on " + u.EmailVerifiedAt.Format("2006-01-02")
				}
			}
		}
		id := html.EscapeString(u.ID)
		name := html.EscapeString(u.Name)
		if name == "" || name == id {
			name = id
		} else {
			name += ` <span class="text-muted">@` + id + `</span>`
		}
		sb.WriteString(`<details class="collection-item collection-disclosure" data-user-record><summary><span class="user-identity">` + name + `</span>` + statusHTML + `</summary>` +
			`<div class="user-details"><dl><dt>Username</dt><dd><a href="/@` + id + `">@` + id + `</a></dd><dt>Email</dt><dd>` + email + `</dd><dt>Joined</dt><dd>` + created + `</dd></dl>` +
			actionsHTML + `</div></details>`)
	}
	sb.WriteString(`</div>`)
	if query == "" {
		sb.WriteString(page.Nav("/admin/users?tab=" + tab + "&size=" + userPageChoice(r)))
	} else {
		if page.Page > 1 {
			sb.WriteString(userSearchForm(r, tab, query, page.Page-1, "Previous"))
		}
		if page.Page < page.Pages {
			sb.WriteString(userSearchForm(r, tab, query, page.Page+1, "Next"))
		}
	}
	app.Respond(w, r, app.Response{Title: "Users", Description: "Accounts on this instance", HTML: sb.String()})
}

func matchesUser(u *auth.Account, query string) bool {
	query = strings.ToLower(query)
	return query == "" || strings.Contains(strings.ToLower(u.ID), query) || strings.Contains(strings.ToLower(u.Name), query)
}

func userSearchForm(r *http.Request, tab, query string, page int, label string) string {
	action := fmt.Sprintf("/admin/users?tab=%s&amp;page=%d&amp;size=%s", tab, page, userPageChoice(r))
	fields := app.CSRFField(auth.CSRFToken(r)) + `<input type="hidden" name="action" value="search">`
	if label != "Search" {
		return `<form class="form-actions" method="POST" action="` + action + `">` + fields + `<input type="hidden" name="q" value="` + html.EscapeString(query) + `"><button type="submit">` + html.EscapeString(label) + `</button></form>`
	}
	var size strings.Builder
	size.WriteString(`<label class="filter-control" for="user-page-size">Per page<select id="user-page-size" name="size" data-submit-on-change>`)
	for _, value := range []string{"25", "50", "100", "all"} {
		selected := ""
		if value == userPageChoice(r) {
			selected = " selected"
		}
		size.WriteString(`<option value="` + value + `"` + selected + `>` + strings.Title(value) + `</option>`)
	}
	size.WriteString(`</select></label>`)
	return `<form class="filtered-search" role="search" method="POST" action="` + action + `">` + fields + `<div class="search-bar"><input type="search" name="q" aria-label="Search users" placeholder="Name or username" value="` + html.EscapeString(query) + `"><button type="submit">Search</button></div>` + size.String() + `</form>`
}

// back is the way up, in the same words and the same place on every page.
//
// It was "← Admin" on four pages and "← Back to Admin" on five, at the top on
// some and the bottom on others, and on one page both. The top: a way out
// belongs where you can see it without reading to the end.

func userPageChoice(r *http.Request) string {
	value := r.PostFormValue("size")
	if value == "" {
		value = r.URL.Query().Get("size")
	}
	switch value {
	case "25", "50", "100", "all":
		return value
	}
	return "100"
}
func userPageSize(r *http.Request, total int) int {
	if userPageChoice(r) == "all" {
		return max(total, 1)
	}
	size, _ := strconv.Atoi(userPageChoice(r))
	return size
}
