// Package account is signing in, signing up, and everything on /account.
//
// It lived in internal/app, which is the UI framework: response helpers, the
// page shell, markdown rendering. 127 packages import that framework, and every
// one of them was pulling in the login page, the Google OAuth flow, WebAuthn
// and API token management in order to get app.RespondJSON.
//
// These are pages, and Account is a place in the product, so this is a
// top-level package like home, admin and wallet rather than another corner of
// the framework. What is left in internal/app is what those 127 packages
// actually wanted.

package account

import (
	"fmt"
	htmlpkg "html"
	"mu/agent"
	"mu/x402/billing"
	"mu/x402/registration"
	"net/http"
	"net/url"
	"strings"

	"mu/internal/app"
	"mu/internal/origin"
	"mu/internal/push"
	"mu/internal/sshaccess"
	"sort"

	"mu/internal/auth"
	"mu/service/sms"
)

var LoginTemplate = `
	<p id="auth-status" role="status"></p><form id="login" action="/login%s" method="POST" class="form page-stack">
	  <h1 class="text-center">Log in</h1>
	  %s
	  %s
	  <label class="field-label">Username<input id="id" name="id" autocomplete="username" required></label>
	  <label class="field-label">Password<input id="secret" name="secret" type="password" autocomplete="current-password" required></label>

	  <button>Log in</button>
	</form>
	<div id="passkey-login" class="d-none text-center mt-5">
	  <p class="text-muted">or</p>
	  <button onclick="loginWithPasskey()">Login with Passkey</button>
	</div>
	<p class="text-center mt-5"><a href="/signup">Sign up</a> if you don't have an account</p>

`

var SignupTemplate = `
	<form id="signup" action="/signup%s" method="POST" class="form page-stack">
	  <h1 class="text-center">Create your account</h1>
	  %s
	  %s
	  %s
	  <label class="field-label">Username<input id="id" name="id" autocomplete="username" minlength="4" maxlength="24" pattern="[a-z][a-z0-9_]{3,23}" aria-describedby="username-help" required></label><small id="username-help" class="text-muted">4–24 characters. Start with a letter; use lowercase letters, numbers or underscores.</small>
	  <label class="field-label">Password<input id="secret" name="secret" type="password" autocomplete="new-password" minlength="6" aria-describedby="password-help" required></label><small id="password-help" class="text-muted">At least 6 characters.</small>
	  %s
	  %s

	  <button>Create account</button>
	</form>
	<p class="text-center mt-5"><a href="/login">Log in</a> if you have an account</p>
`

// renderSignup renders the signup template with a fresh captcha challenge
// and the given error HTML (or empty string).
func renderSignup(errHTML string) string { return renderSignupTo(errHTML, "") }

// renderSignupTo threads a redirect through the form action. Without it the
// POST goes to a bare /signup and the destination is lost between showing the
// form and submitting it — which is how someone sent here by a client's OAuth
// flow would create an account and then land on /home, with the client still
// waiting.
func renderSignupTo(errHTML, redirectParam string) string {
	return renderSignupInvite(errHTML, redirectParam, "")
}

func renderSignupInvite(errHTML, redirectParam, invite string) string {
	c := app.NewCaptchaChallenge()
	inviteField := ""
	if invite != "" {
		inviteField = fmt.Sprintf(`<input type="hidden" name="invite" value="%s">`, htmlpkg.EscapeString(invite))
	}
	// The button is a template slot, not a search-and-replace on the heading.
	//
	// It used to be injected by replacing the literal `<h1>Signup</h1>`, so
	// rewriting that heading — which happened when these pages were given the
	// landing's copy — silently deleted Sign up with Google from the page. No
	// error, no test, nothing in a diff to notice: the replace simply matched
	// nothing and returned the string unchanged. A slot cannot miss.
	planHint := ""
	values, _ := url.ParseQuery(strings.TrimPrefix(redirectParam, "?"))
	for _, tier := range []string{"starter", "pro"} {
		if values.Get("redirect") == "/account?plan="+tier+"#subscription" {
			if plan, ok := billing.SubscriptionPlan(tier); ok {
				planHint = `<p class="text-center">` + plan.Name + ` · ` + billing.Money(plan.Cents) + `/month. Payment follows signup.</p>`
			}
		}
	}

	return app.ConsoleHTML("Sign up", fmt.Sprintf(SignupTemplate, redirectParam, planHint,
		googleButtonHTML("Sign up with Google"), errHTML, app.CaptchaHTML(c), inviteField), nil)
}

// renderRequestInvitePage shows the "request an invite" form that
// replaces the dead-end "invite only" page. Captcha-protected and
// rate-limited by IP so it can't be flooded.
func renderRequestInvitePage(w http.ResponseWriter, r *http.Request, message string) {
	c := app.NewCaptchaChallenge()
	msg := message
	if msg == "" {
		msg = `<p>Micro is currently invite-only. Leave your email and we'll send you an invite when we open up more seats.</p>`
	}
	body := fmt.Sprintf(`<div class="card w-440 centered">
<h3>Request an invite</h3>
%s
<form method="POST" action="/request-invite" class="form mt-3">
  <input type="email" name="email" placeholder="your@email.com" required class="w-full mb-2">
  <input type="text" name="reason" placeholder="Why you'd like to join (optional)" maxlength="500" class="w-full mb-2">
  %s
  <button type="submit">Request invite</button>
</form>
<p class="text-muted text-sm mt-3">Already have an invite? <a href="/login">Log in</a> or paste your link.</p>
</div>`, msg, app.CaptchaHTML(c))
	app.Respond(w, r, app.Response{Title: "Request an Invite", Description: "Request an invite to Micro", HTML: body})
}

// InviteHandler lets any logged-in user invite someone by email.
func InviteHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	_, acc, err := auth.RequireSession(r)
	if err != nil {
		app.RedirectToLogin(w, r)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		app.MethodNotAllowed(w, r)
		return
	}
	auth.SetCSRFCookie(w, r)
	if r.Method == http.MethodPost {
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		if err := r.ParseForm(); err != nil {
			app.BadRequest(w, r, "Invalid invitation")
			return
		}
		if !auth.StrictCSRF(r) {
			app.Forbidden(w, r, "Reload and try again")
			return
		}
		email := strings.TrimSpace(r.PostFormValue("email"))
		if !app.ValidEmail(email) {
			app.BadRequest(w, r, "Enter a valid email address")
			return
		}
		if err := auth.CheckPostRate(acc.ID); err != nil {
			app.RespondError(w, 429, err.Error())
			return
		}
		code, err := auth.CreateInvite(email, acc.ID)
		if err != nil {
			app.ServerError(w, r, "Could not create invitation")
			return
		}
		link := origin.URL(r) + "/signup?invite=" + code
		delivered := false
		if app.EmailSender != nil {
			plain := fmt.Sprintf("%s invited you to join Micro.\n\nSign up here: %s", acc.Name, link)
			message := fmt.Sprintf(`<p>%s invited you to join Micro.</p><p><a href="%s">Sign up here</a></p>`, htmlpkg.EscapeString(acc.Name), htmlpkg.EscapeString(link))
			delivered = app.EmailSender(email, acc.Name+" invited you to Micro", plain, message, "") == nil
		}
		status := "Email could not be sent. Copy the invitation link and share it yourself."
		if app.EmailSender == nil {
			status = "Email is not configured. Copy the invitation link and share it yourself."
		}
		if delivered {
			status = "The invitation email was sent. You can also share the link yourself."
		}
		body := fmt.Sprintf(`<div class="page-stack"><p>Invitation created for <strong>%s</strong>.</p><p role="status">%s</p><label class="field-label">Single-use invitation link<input type="text" readonly value="%s"></label><p>Anyone with this link can use it to create an account. Share it only with the person you are inviting.</p><div class="form-actions"><a href="/invite">Invite another</a><a href="/home">Home</a></div></div>`, htmlpkg.EscapeString(email), status, htmlpkg.EscapeString(link))
		app.Respond(w, r, app.Response{Title: "Invitation created", HTML: body})
		return
	}
	body := `<p>Create a single-use signup link. If email is configured, we will also try to send it.</p><form method="POST" action="/invite" class="form record-editor">` + app.CSRFField(auth.CSRFToken(r)) + `<label class="field-label">Email<input type="email" name="email" autocomplete="email" required></label><div class="form-actions"><button type="submit">Create invitation</button></div></form>`
	app.Respond(w, r, app.Response{Title: "Invite someone", HTML: app.EditorPage("/home", "Home", body)})
}

// RequestInvite handles POST /request-invite — someone is asking to
// join. Validates captcha + rate limit, stores the request for admin
// review.
func RequestInvite(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" {
		renderRequestInvitePage(w, r, "")
		return
	}
	if r.Method != "POST" {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	r.ParseForm()

	if err := app.VerifyCaptchaRequest(r); err != nil {
		renderRequestInvitePage(w, r, fmt.Sprintf(`<p class="text-error">%s</p>`, err.Error()))
		return
	}

	// Per-IP rate limit reuses the signup bucket — same spam concern.
	ip := app.ClientIP(r)
	if !registration.Allowed(ip) {
		renderRequestInvitePage(w, r, `<p class="text-error">Too many requests from your network. Please try again later.</p>`)
		return
	}

	email := strings.TrimSpace(r.FormValue("email"))
	reason := strings.TrimSpace(r.FormValue("reason"))
	if email == "" || !strings.Contains(email, "@") {
		renderRequestInvitePage(w, r, `<p class="text-error">Please enter a valid email address.</p>`)
		return
	}

	if err := auth.CreateInviteRequest(email, reason, ip); err != nil {
		renderRequestInvitePage(w, r, fmt.Sprintf(`<p class="text-error">%s</p>`, err.Error()))
		return
	}
	app.Log("auth", "Invite request from %s (%s)", email, ip)

	body := fmt.Sprintf(`<div class="card w-440 centered">
<h3>Thanks — we got your request</h3>
<p>We'll email <strong>%s</strong> if we have a seat for you.</p>
<p class="mt-3"><a href="/">Back</a></p>
</div>`, htmlpkg.EscapeString(email))
	app.Respond(w, r, app.Response{Title: "Request Received", Description: "Invite request received", HTML: body})
}

// Login handler
func Login(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		if _, acc := auth.TrySession(r); acc != nil {
			http.Redirect(w, r, safeRedirect(r), http.StatusSeeOther)
			return
		}
	}
	w.Header().Set("Cache-Control", "private, no-store")
	renderLogin := func(to, msg string) string { return accountFormValues(loginPage(to, msg), r) }
	if r.Method == "GET" {
		// Preserve redirect parameter in form action
		redirectParam := ""
		if redirect := safeRedirect(r); redirect != "/" {
			redirectParam = "?redirect=" + url.QueryEscape(redirect)
		}
		w.Write([]byte(renderLogin(redirectParam, "")))
		return
	}

	if r.Method == "POST" {
		r.ParseForm()

		id := r.Form.Get("id")
		secret := r.Form.Get("secret")

		// Preserve redirect parameter for error messages
		redirectParam := ""
		if redirect := safeRedirect(r); redirect != "/" {
			redirectParam = "?redirect=" + url.QueryEscape(redirect)
		}

		if len(id) == 0 {
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(renderLogin(redirectParam, `<p class="text-error">Username is required</p>`)))
			return
		}
		if len(secret) == 0 {
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(renderLogin(redirectParam, `<p class="text-error">Password is required</p>`)))
			return
		}

		sess, err := auth.Login(id, secret)
		if err != nil {
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(renderLogin(redirectParam, `<p class="text-error">Invalid username or password</p>`)))
			return
		}

		billing.RetrySignup(sess.Account)

		var secure bool

		if h := r.Header.Get("X-Forwarded-Proto"); h == "https" {
			secure = true
		}

		// set a new token
		http.SetCookie(w, &http.Cookie{
			Name:     "session",
			Value:    sess.Token,
			Path:     "/",
			MaxAge:   2592000,
			Secure:   secure,
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
		})

		http.Redirect(w, r, safeRedirect(r), 302)
		return
	}
}

// Signup handler
func Signup(w http.ResponseWriter, r *http.Request) {
	// Each form contains a short-lived captcha and optional referral state.
	w.Header().Set("Cache-Control", "private, no-store")
	// Thread the invite code through renders so the hidden field persists.
	invCode := r.URL.Query().Get("invite")
	if r.Method == "POST" {
		if v := r.FormValue("invite"); v != "" {
			invCode = v
		}
	}
	// Keep referral state on this request, never shared between visitors.
	render := func(errHTML, redirectParam string) string {
		return accountFormValues(renderSignupInvite(errHTML, redirectParam, invCode), r)
	}

	// Carried through every render so the POST keeps it — see renderSignupTo.
	redirectParam := ""
	if to := safeRedirect(r); to != "/" {
		redirectParam = "?redirect=" + url.QueryEscape(to)
	}

	// Invite codes are optional — if one is provided (referral link),
	// it's consumed after signup for tracking. Signup works without one.
	// When INVITE_ONLY=true, a valid code IS required.
	if auth.InviteOnly() && invCode == "" {
		renderRequestInvitePage(w, r, "")
		return
	}
	if auth.InviteOnly() && invCode != "" {
		if err := auth.ValidateInvite(invCode); err != nil {
			w.Write([]byte(render(fmt.Sprintf(`<p class="text-error">%s</p>`, err.Error()), redirectParam)))
			return
		}
	}

	if r.Method == "GET" {
		w.Write([]byte(render("", redirectParam)))
		return
	}

	if r.Method == "POST" {
		sess, err := registration.Create(r)
		if err != nil {
			w.Write([]byte(render(`<p class="text-error">`+htmlpkg.EscapeString(err.Error())+`</p>`, redirectParam)))
			return
		}

		var secure bool

		if h := r.Header.Get("X-Forwarded-Proto"); h == "https" {
			secure = true
		}

		// set a new token
		http.SetCookie(w, &http.Cookie{
			Name:     "session",
			Value:    sess.Token,
			Path:     "/",
			MaxAge:   2592000,
			Secure:   secure,
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
		})

		// Back to wherever they were sent from, which for someone arriving
		// through a client's OAuth flow is /oauth/authorize — they now have a
		// session, so it issues the code without asking anything twice.
		http.Redirect(w, r, safeRedirect(r), 302)
		return
	}
}

func Account(w http.ResponseWriter, r *http.Request) {
	_, acc, err := auth.RequireSession(r)
	if err != nil {
		app.RedirectToLogin(w, r)
		return
	}

	if agent.HandleConnection(w, r, acc.ID) {
		return
	}
	if r.URL.Path == "/account/avatar" {
		avatarHandler(w, r, acc)
		return
	}

	if handleSSHKey(w, r, acc.ID) {
		return
	}

	// Real destinations share the same authenticated mutation and JSON handling.
	accountPath := "/account"
	switch r.URL.Path {
	case "/account/connections":
		accountPath = "/account/tokens"
	case "/account/billing":
		accountPath = "/account/usage"
	case "/account/developer":
		accountPath = "/account/tokens"
	}
	if r.Method == http.MethodGet && !app.WantsJSON(r) {
		if r.URL.Query().Get("linked") == "google" || r.URL.Query().Get("connection") != "" {
			accountPath = "/account"
		}
		if r.URL.Path != accountPath {
			target := accountPath
			if r.URL.RawQuery != "" {
				target += "?" + r.URL.RawQuery
			}
			http.Redirect(w, r, target, http.StatusSeeOther)
			return
		}
	}
	title := "Account"
	// Handle account settings and email verification.
	if r.Method == "POST" {
		r.ParseForm()

		if r.PostForm.Get("disconnect_google_signin") != "" {
			if !auth.StrictCSRF(r) {
				app.Forbidden(w, r, "Invalid form token")
				return
			}
			if err := auth.DisableGoogleSignIn(acc.ID); err != nil {
				app.BadRequest(w, r, err.Error())
				return
			}
			http.Redirect(w, r, "/account", http.StatusSeeOther)
			return
		}

		// Copies of arriving mail, on or off. The way out is also in every
		// forwarded message — see service/mail/unsubscribe.go — because somebody
		// who wants them to stop should not have to find this page. This is the
		// way back on.
		if state := strings.TrimSpace(r.Form.Get("forwarding")); state != "" {
			SetMailForwarding(acc.ID, state == "on")
			http.Redirect(w, r, accountPath, http.StatusSeeOther)
			return
		}

		// Email verification request
		if email := strings.TrimSpace(r.Form.Get("email")); email != "" {
			handleVerifyStart(w, r, acc, email)
			return
		}

		// And the same three for a phone number. Handled here rather than
		// posted at /sms so that the section behaves like every other one on
		// this page: submit, land back here, see the result.
		if number := strings.TrimSpace(r.Form.Get("verify_number")); number != "" {
			if err := sms.StartVerify(acc.ID, number); err != nil {
				app.Error(w, r, http.StatusBadRequest, err.Error())
				return
			}
			http.Redirect(w, r, accountPath, http.StatusSeeOther)
			return
		}
		if number := strings.TrimSpace(r.Form.Get("confirm_number")); number != "" {
			if err := sms.Confirm(acc.ID, number, r.Form.Get("code")); err != nil {
				app.Error(w, r, http.StatusBadRequest, err.Error())
				return
			}
			http.Redirect(w, r, accountPath, http.StatusSeeOther)
			return
		}
		if number := strings.TrimSpace(r.Form.Get("forget_number")); number != "" {
			sms.Forget(acc.ID, number)
			http.Redirect(w, r, accountPath, http.StatusSeeOther)
			return
		}

		// The display name, which had no way to be changed.
		//
		// It is set once at signup — optionally — and then shown on the profile,
		// in mail, in invites and on every post, with no form anywhere that
		// edits it. Somebody who skipped it, or typed it wrong, or changed their
		// name, had to ask an admin.
		//
		// Not the username: that is the id, it is in addresses and URLs that
		// other people hold, and renaming it is a different operation with
		// different consequences.
		if r.Form.Get("display_name") != "" || r.Form.Get("save_name") != "" {
			name := strings.TrimSpace(r.Form.Get("display_name"))
			if len(name) > 60 {
				name = strings.TrimSpace(name[:60])
			}
			// Empty is allowed and means "no display name" — the id stands in,
			// which is what an account that never set one already does.
			if name == "" {
				name = acc.ID
			}
			acc.Name = name
			auth.UpdateAccount(acc) //nolint:errcheck
			http.Redirect(w, r, accountPath+"?saved=name", http.StatusSeeOther)
			return
		}

		// Setting a password, which nothing could do before — see
		// internal/auth/password.go for why that mattered more than it sounds.
		//
		// No current password asked for. The session is the authority, and it has
		// to be: the accounts that most need this are the ones whose password is
		// a random string they were never shown.
		if pw := r.Form.Get("new_secret"); pw != "" || r.Form.Get("save_secret") != "" {
			if pw != r.Form.Get("confirm_secret") {
				http.Redirect(w, r, accountPath+"?error="+url.QueryEscape("Those two passwords are not the same."), http.StatusSeeOther)
				return
			}
			if err := auth.SetSecret(acc.ID, pw); err != nil {
				http.Redirect(w, r, accountPath+"?error="+url.QueryEscape(err.Error()), http.StatusSeeOther)
				return
			}
			http.Redirect(w, r, accountPath+"?saved=password", http.StatusSeeOther)
			return
		}

		// Giving up an address that was proved by code.
		//
		// The sign-in address is not removable here — it is what a password
		// reset goes to, and it is changed by verifying a new one, which is a
		// different operation. These are the extras.
		if addr := strings.TrimSpace(r.Form.Get("forget_address")); addr != "" {
			if err := auth.RemoveVerifiedAddress(acc.ID, addr); err != nil {
				http.Redirect(w, r, accountPath+"?error="+url.QueryEscape(err.Error()), http.StatusSeeOther)
				return
			}
			http.Redirect(w, r, accountPath+"?saved=address", http.StatusSeeOther)
			return
		}

		// Chat channel link code generation

		http.Redirect(w, r, accountPath, http.StatusSeeOther)
		return
	}

	if app.WantsJSON(r) {
		clientAccount(w, r, acc)
		return
	}
	notice := ""
	switch r.URL.Query().Get("saved") {
	case "converted":
		notice = app.Notice("USDC converted to account credits.")
	case "name":
		notice = app.Notice("Name saved.")
	case "password":
		notice = app.Notice("Password saved.")
	case "address":
		notice = app.Notice("Address removed.")
	}
	if msg := r.URL.Query().Get("error"); msg != "" {
		notice = app.Problem(msg)
	}

	content := ""
	// The languages this instance speaks, as options rather than as markup.
	currentLang := acc.Language
	if currentLang == "" {
		currentLang = "en"
	}
	langs := make([]app.Option, 0, len(app.SupportedLanguages))
	for code, name := range app.SupportedLanguages {
		langs = append(langs, app.Option{Value: code, Label: name, On: code == currentLang})
	}
	sort.Slice(langs, func(i, j int) bool { return langs[i].Label < langs[j].Label })

	profile := app.SectionID("profile", "Name",
		`<p><strong><a href="/@`+htmlpkg.EscapeString(acc.ID)+`">`+
			htmlpkg.EscapeString(acc.ID)+`</a></strong> · `+htmlpkg.EscapeString(acc.Name)+
			` · Joined `+acc.Created.Format("January 2, 2006")+`</p>`,
		app.Form{Action: "/account", Inline: true,
			Hidden: map[string]string{"save_name": "1"},
			Fields: []app.Field{{Name: "display_name", Value: acc.Name, Max: 60,
				Placeholder: "Display name"}},
			Submit: "Save"}.HTML(),
		app.Note("Your display name. Your username, @"+acc.ID+
			", is the one in addresses and links and does not change."))

	language := app.Section("Language",
		app.Form{Action: "/account", Inline: true,
			Fields: []app.Field{{Name: "language", Options: langs}},
			Submit: "Save"}.HTML())

	title = "Account"
	if r.URL.Query().Get("linked") == "google" {
		notice = app.Notice("Google connected.") + notice
	}
	content = billing.Summary(acc) + billing.SubscriptionSummary(r, acc)
	if billing.Monthly(acc.ID).Credits > 0 {
		content += `<nav class="form-actions"><a href="/work?view=scheduled">Scheduled updates</a>`
		if billing.Tier(acc.ID) == "pro" {
			content += `<a href="/work?view=scheduled#research">Research</a>`
		}
		content += `</nav>`
	}
	content += `<section id="details" class="account-group"><h2>Personal information</h2>` + profile + avatarCard(r, acc) + renderEmailCard(acc) + renderPhoneCard(acc.ID) + language + PlaceCard(r, acc.ID) + `</section>`
	content += `<section id="security" class="account-group"><h2>Security</h2>` + passwordCard(acc) + PasskeyListHTML(acc.ID) + sshaccess.Card(r, acc.ID, "/account", "SSH keys", "Use a public SSH key for terminal and SFTP access. Add your .pub file contents and keep the private key on your device.", "ssh") + `</section>`
	content += app.SectionID("notifications", "Notifications", forwardingToggle(acc), push.Card(r, acc.ID, "This device"))
	content += `<section class="account-group" id="connections"><h2>Connections</h2>` + agent.ConnectionSettings(acc.ID, auth.CSRFToken(r)) + renderGoogleCard(r, acc, r.URL.Query().Get("connection")) + codexCard(acc) + `</section>`

	// Forms return to their owning tab; credentials and mutations stay in POST.
	content = strings.ReplaceAll(content, `action="/account"`, `action="`+accountPath+`"`)
	active := accountPath
	links := Navigation(active)
	if active == "/account" {
		links = ""
		content += app.SectionID("data", "Your data", `<p>Export your conversations, mail, notes, files, apps, agents and workflows as a ZIP archive.</p><form method="post" action="/account/export" class="form-actions">`+app.CSRFField(auth.CSRFToken(r))+`<button type="submit">Download export</button></form><p class="text-muted">Credentials, payment methods, provider settings and wallet private keys are not included. The manifest lists what is included.</p><h3>Import data</h3><p>Move private notes, files, generated images, app data, contacts, conversation history, agent definitions, Studio workflow definitions and historical mail from a Micro account export into this account. Existing data is never overwritten, matching items are skipped, and imported items start private.</p><form method="post" action="/account/import" enctype="multipart/form-data" class="form page-stack">`+app.CSRFField(auth.CSRFToken(r))+`<label class="field-label">Micro export ZIP<input type="file" name="archive" accept=".zip,application/zip" required></label><label class="choice"><input type="checkbox" name="confirm" value="private" required> Import supported workspace data as private data in this account</label><div class="form-actions"><button type="submit">Import data</button></div></form><p class="text-muted">Restored agents keep their name, description, instruction and available service choices, but remain dormant until you review and save their scope in Studio. Credentials, payments, publishing, app settings, model choice and mail addresses are not restored. Mail content and attachments are restored as history without delivery authentication, agent tags or provider connections. Only generated images whose bytes are included in the export are restored. Conversation transcripts retain addresses and participants, but live agent, workflow, attachment and provider connections are not restored. Workflow definitions retain their steps, but schedules, run history and grants are not restored. App definitions are not installed by an import; install the same app separately to use its restored data. Account identity, credentials, connections, sharing, schedules and payment records are not restored. Keep the original export while import coverage expands.</p><p><a href="/help/hosting#data-storage">Backups and exports</a></p>`)
		content += app.SectionID("clients", "Clients and developer access", `<p>Connect your own mail, chat, file and terminal clients, apps and agents.</p><div class="form-actions"><a class="btn" href="/download">Download</a><a class="link-button" href="/account/clients">Client setup</a><a class="link-button" href="/account/tokens">Tokens</a><a class="link-button" href="/developers">Developers</a></div><p><a href="/api">API</a> · <a href="/tools">Tools</a> · <a href="/x402">x402</a></p><p>Use scoped tokens or SSH keys for external clients, not your account password.</p>`)
	}
	content = links + notice + `<div class="page-stack settings-sections account-sections">` + content + `</div>`

	// app.RenderHTMLForRequest, not app.RenderHTML: the latter hard-codes a nil account,
	// so every part of the chrome that depends on knowing who is signed in went
	// missing on the one page you reach by being signed in.
	app.Respond(w, r, app.Response{Title: title, Description: title, HTML: content})
}

// agentNumber is the number the agent texts from, for saving as a contact.
//
// Drawn only when the instance has one. A line saying where texts come from,
// on an instance that cannot send any, is furniture that teaches the page is
// broken.
func agentNumber() string {
	from := strings.TrimSpace(sms.From())
	if from == "" {
		return ""
	}
	return app.NoteHTML("It texts you from <code>" + htmlpkg.EscapeString(from) +
		"</code>. Save that as " + htmlpkg.EscapeString(auth.MicroName) +
		" and you can write to it from your phone.")
}

// Verify handles GET /verify?token=XXX — consumes a verification token
// and marks the account as verified.
func Verify(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSpace(r.URL.Query().Get("token"))
	if token == "" {
		app.BadRequest(w, r, "Missing verification token")
		return
	}
	acc, err := auth.ConsumeEmailVerificationToken(token)
	if err != nil {
		app.BadRequest(w, r, err.Error())
		return
	}
	app.Log("auth", "Email verified for account %s (%s)", acc.ID, acc.Email)

	body := fmt.Sprintf(`<div class="card">
<h4>Email verified ✓</h4>
<p>Thanks, <strong>%s</strong>. Your email is verified. Micro can now recognise email from you.</p>
<p><a href="/" class="btn">Go home</a> &nbsp; <a href="/account">Account</a></p>
</div>`, htmlpkg.EscapeString(acc.Name))
	app.Respond(w, r, app.Response{Title: "Verified", Description: "Email verified", HTML: body})
}

// passwordCard is where a password gets set, which was nowhere.
//
// Two headings for one form, because the two situations are genuinely
// different. An account made through Google has a password — a random 24
// characters it was never told — so the export page asked for it, refused
// whatever was typed, and suggested setting one, which could not be done. That
// account needs to be told it has none. An account that chose one needs to know
// this replaces it.
// A third state, because there are three and there were two.
//
// HasSecret is false for two different accounts: one made through Google, which
// genuinely has no password its owner could type, and one made before SecretSet
// existed, which may well have a chosen password. Nothing distinguishes them —
// no field records how an account was created, which is the reason the flag was
// added — so the note for that case has to describe what the form does without
// asserting which of the two the reader is.
//
// It asserted. "This account signs in with Google or a passkey and has no
// password you could type" is a definite claim about the reader's account, and
// it is wrong for every account that predates the flag, told to somebody who
// knows perfectly well they typed a password at signup. Being wrong about
// somebody's own credentials is a good way to make them doubt the rest of the
// page.

func Logout(w http.ResponseWriter, r *http.Request) {
	sess, _, err := auth.RequireSession(r)
	if err != nil {
		http.Redirect(w, r, "/", 302)
		return
	}

	var secure bool

	if h := r.Header.Get("X-Forwarded-Proto"); h == "https" {
		secure = true
	}
	// delete the session cookie
	http.SetCookie(w, &http.Cookie{
		Name:     "session",
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		Secure:   secure,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	auth.Logout(sess.Token)
	http.Redirect(w, r, "/", 302)
}

// safeRedirect is where to send someone after they sign in or sign up.
//
// Same-site only: a path starting with a single slash. Anything else — an
// absolute URL, or "//evil.example" which a browser reads as one — falls back
// to /home. An open redirect on a login page is a phishing primitive, and this
// one is reachable from a link an OAuth client hands to a user.
// safeRedirect is where signing in lands you.
//
// Where you were going, when you were going somewhere — signing in should
// finish the thing you were doing. Otherwise Home: the public front door has
// become this person's place, with their assistant and context in it.
func safeRedirect(r *http.Request) string {
	to := r.URL.Query().Get("redirect")
	if to == "" {
		to = r.URL.Query().Get("next")
	}
	return SafeRedirectTo(to)
}

// SafeRedirectTo is where to send somebody after signing in: back where they
// were, or the front door.
//
// Everything here is about one attack. This value arrives on a URL anybody can
// write, and it ends up in a Location header — so a link to our own login page
// can be made to land somebody on a site of the attacker's choosing, wearing
// our domain in the address bar on the way. That is what makes a phishing page
// convincing, and it is why the only thing accepted is a path on this instance.
//
// A leading slash and not two was the whole check, and it is not enough:
//
//   - "//evil.example" is protocol-relative and was already refused.
//   - "/\evil.example" is not, and browsers normalise the backslash to a
//     slash, so it becomes the case above after the check has passed.
//   - "/	//evil.example" and friends: control characters are stripped by the
//     parser, so the string checked is not the string followed.
//
// So: one leading slash, and the character after it may not be another slash
// or a backslash. No control characters anywhere. Nothing that would send
// somebody straight back to a login page, which is a loop rather than a
// vulnerability but is still not a destination.
func SafeRedirectTo(to string) string {
	const home = "/"
	if to == "" || to[0] != '/' {
		return home
	}
	if len(to) > 1 && (to[1] == '/' || to[1] == '\\') {
		return home
	}
	for _, c := range to {
		// Control characters and anything a URL parser might strip or fold.
		// The check has to be on the bytes that were sent, because what a
		// browser follows is what is left after it has removed these.
		if c < 0x20 || c == 0x7f {
			return home
		}
	}
	if path := strings.SplitN(to, "?", 2)[0]; path == "/login" || path == "/logout" || path == "/signup" {
		return home
	}
	return to
}

// handleVerifyStart processes the email submission on /account, generates
// a verification token, and sends an email containing the verify link.
func handleVerifyStart(w http.ResponseWriter, r *http.Request, acc *auth.Account, email string) {
	if err := registration.SendVerification(acc, email, app.PublicURL()); err != nil {
		app.BadRequest(w, r, err.Error())
		return
	}

	http.Redirect(w, r, "/account", http.StatusSeeOther)
}

// Preserve non-secret form fields on errors and the destination between auth pages.
func accountFormValues(page string, r *http.Request) string {
	if token := auth.CSRFToken(r); token != "" {
		page = strings.ReplaceAll(page, "</form>", `<input type="hidden" name="_csrf" value="`+htmlpkg.EscapeString(token)+`"></form>`)
	}
	if r.Method == "POST" {
		for _, name := range []string{"id"} {
			marker := `id="` + name + `" name="` + name + `"`
			page = strings.Replace(page, marker, marker+` value="`+htmlpkg.EscapeString(r.FormValue(name))+`"`, 1)
		}
	}
	if to := safeRedirect(r); to != "/" {
		for _, route := range []string{"/login", "/signup", "/oauth2/google"} {
			page = strings.ReplaceAll(page, `href="`+route+`"`, `href="`+route+`?redirect=`+htmlpkg.EscapeString(url.QueryEscape(SafeRedirectTo(to)))+`"`)
		}
	}
	return page
}

func otherAddresses(acc *auth.Account) string {
	var extra []string
	for _, a := range acc.Verified() {
		if !strings.EqualFold(a, acc.Email) {
			extra = append(extra, a)
		}
	}
	if len(extra) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(app.Note("Also proved yours — mail from these reaches your agents:"))
	b.WriteString(`<ul class="addr-list">`)
	for _, a := range extra {
		b.WriteString(`<li><code>` + htmlpkg.EscapeString(a) + `</code>` +
			app.Form{Action: "/account", Class: "addr-drop",
				Hidden: map[string]string{"forget_address": a},
				Extra:  []app.Button{{Label: "remove", Kind: app.Danger}}}.HTML() +
			`</li>`)
	}
	b.WriteString(`</ul>`)
	return b.String()
}

func renderPhoneCard(accountID string) string {
	if !sms.Configured() {
		return ""
	}

	mine := sms.Numbers(accountID)
	if len(mine) > 0 {
		var b strings.Builder

		for _, n := range mine {
			b.WriteString(`<div class="form-actions"><span><strong>` + htmlpkg.EscapeString(n) + `</strong> — verified</span>` +
				app.Form{Action: "/account", Inline: true,
					Hidden: map[string]string{"forget_number": n},
					Submit: "Forget"}.HTML() + `</div>`)
		}
		return app.SectionID("phone", "Phone",
			b.String(),
			app.Note("Micro recognises messages from this number as yours, on SMS or WhatsApp."),
			// The other direction, which this card never mentioned.
			//
			// Every section on this page asks the same question — prove this is
			// yours, so we will listen to it — and none of them says how the
			// agent reaches you or what number it comes from. So the one thing
			// somebody needs in order to save the contact was on the page
			// nowhere, and the number arrived unannounced in a text about a
			// code. See #1485.
			agentNumber(),
			app.Form{Action: "/account", Inline: true,
				Fields: []app.Field{{Name: "verify_number", Type: "tel", Required: true,
					Placeholder: "+447700900123"}},
				Submit: "Verify another"}.HTML())
	}

	// Waiting for the code it just texted.
	if pending, ok := sms.Pending(accountID); ok {
		return app.SectionID("phone", "Phone",
			`<p>A code was texted to <strong>`+htmlpkg.EscapeString(pending)+`</strong>.</p>`,
			app.Form{Action: "/account", Inline: true,
				Hidden: map[string]string{"confirm_number": pending},
				Fields: []app.Field{{Name: "code", Required: true, Placeholder: "123456"}},
				Submit: "Confirm"}.HTML())
	}

	return app.SectionID("phone", "Phone",
		app.Note("Verify your number so Micro can recognise you on SMS or WhatsApp."),
		app.Form{Action: "/account", Inline: true,
			Fields: []app.Field{{Name: "verify_number", Type: "tel", Required: true,
				Placeholder: "+447700900123"}},
			Submit: "Send me a code"}.HTML())
}

func forwardingToggle(acc *auth.Account) string {
	if !acc.EmailVerified || strings.TrimSpace(acc.Email) == "" {
		return app.Note("Verify your email address above to receive email.")
	}
	on := MailForwardingOn(acc.ID)
	state, label, checked := "on", "Off", "false"
	if on {
		state, label, checked = "off", "On", "true"
	}
	return `<p>Email to <strong>` + htmlpkg.EscapeString(acc.Email) + `</strong>.</p><form method="POST" action="/account" class="form-actions"><input type="hidden" name="forwarding" value="` + state + `"><button type="submit" role="switch" aria-checked="` + checked + `" aria-label="Email me incoming mail">Email me incoming mail · ` + label + `</button></form>` +
		app.Note("Sends a copy of incoming mail, including Micro’s emailed replies and briefs. Other Inbox updates are not emailed yet.")
}

func renderEmailCard(acc *auth.Account) string {

	if app.EmailSender == nil {
		return app.Section("Email",
			app.Note("Email verification is not configured on this instance."))
	}

	if acc.EmailVerified {
		// Verified was a dead end: the address showed with a tick and there was
		// no way to change it, and no way to see or drop the others this account
		// had proved. An address is not yours for ever — people leave jobs and
		// close accounts — and the one a password reset goes to is exactly the
		// one somebody needs to be able to move.
		return app.Section("Email",
			`<p><strong>`+htmlpkg.EscapeString(acc.Email)+`</strong> — verified ✓</p>`,
			app.Note("Micro recognises email from this address as yours. It is also used for password recovery. Verifying a different address replaces it."),
			app.Form{Action: "/account", Inline: true,
				Fields: []app.Field{{Name: "email", Type: "email", Required: true,
					Placeholder: "you@example.com"}},
				Submit: "Verify a different address"}.HTML(),
			otherAddresses(acc))
	}

	pending := ""
	if acc.Email != "" {
		pending = app.NoteHTML(`A verification link was sent to <strong>` +
			htmlpkg.EscapeString(acc.Email) + `</strong>. Open it to verify your address. ` +
			`Submit again to resend.`)
	}

	return app.Section("Email",
		`<p>Verify your address to talk to Micro by email and recover your account.</p>`,
		pending,
		app.Form{Action: "/account", Inline: true,
			Fields: []app.Field{{Name: "email", Type: "email", Value: acc.Email,
				Required: true, Placeholder: "you@example.com"}},
			Submit: "Send verification"}.HTML())
}

func passwordCard(acc *auth.Account) string {
	note := "Set a password to sign in with your username. You can also use Google or a passkey."
	if auth.HasSecret(acc.ID) {
		note = "Replaces the one you have. You stay signed in here; other devices are unaffected."
	}

	// "Password", not "Set a password" or "Change password". Both of those are
	// claims about whether the reader already has one, and the flag they rest on
	// is only reliable for accounts created after it existed. The other headings
	// on this page name the thing they are about — Email, Location — and this one
	// can too. The note below still says which of the two this will do.
	return app.Section("Password",
		app.Form{Action: "/account",
			Hidden: map[string]string{"save_secret": "1"},
			Fields: []app.Field{
				{Name: "new_secret", Type: "password", Label: "New password", Wide: true,
					Placeholder: "At least 6 characters"},
				{Name: "confirm_secret", Type: "password", Label: "Again", Wide: true,
					Placeholder: "The same one"},
			},
			Submit: "Save"}.HTML(),
		app.Note(note))
}
