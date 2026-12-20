// Package setup provides the first-run configuration flow for a self-hosted
// instance: a guided web page (and a companion `mu setup` CLI wizard) that
// creates the admin account and, if you have one to hand, selects an AI
// provider — so a fresh `mu --serve` goes from "boots" to "works" without a
// treasure hunt through /admin/config.
//
// # The model is optional, and that is the point
//
// It was required: every branch of ApplyProvider refused, so an instance could
// not be finished without an account at a model vendor. That made a utility
// something you cannot start using until you have signed up for somebody
// else's product, which is the opposite of what running your own server is
// for.
//
// It is also not true of most of what is here. Mail, IMAP, SMTP, XMPP, files,
// notes and the record all work with no model at all — that is the utility,
// and the agent is the upgrade. Blocking the front door on the upgrade
// misdescribed the product to every person who ever installed it.
//
// So the provider can be left for later. The agent says what it needs when it
// is asked something, which it already did: see ErrNoProvider in agent/native.go
// — "An agent with no provider cannot answer. Saying so is the whole handling."
package setup

import (
	"html"
	"net/http"
	"strings"
	"time"

	"mu/internal/app"
	"mu/internal/auth"
)

// Needed reports whether the instance still needs first-run setup — i.e. no
// admin account exists yet. Once an admin exists the flow closes and routing
// stops sending people here.
func Needed() bool {
	return !auth.AdminExists()
}

// Handler serves GET /setup (the form) and POST /setup (apply). It is only open
// while no admin exists; afterwards it redirects to /login so it can't be used
// to mint a second admin.
func Handler(w http.ResponseWriter, r *http.Request) {
	if auth.AdminExists() {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}

	if r.Method == http.MethodPost {
		applySetup(w, r)
		return
	}

	w.Write([]byte(render("", "", Connection{Provider: "later"})))
}

func applySetup(w http.ResponseWriter, r *http.Request) {
	r.ParseForm()
	id := strings.TrimSpace(r.FormValue("username"))
	// The body only. FormValue would also accept ?password=… and write the
	// first admin's password into the access log of whatever is in front.
	secret := r.PostFormValue("password")
	connection := FormConnection(r)

	if id == "" {
		w.Write([]byte(render("Choose a username for your admin account.", id, connection)))
		return
	}
	if len(secret) < 6 {
		w.Write([]byte(render("Password must be at least 6 characters.", id, connection)))
		return
	}

	// Only when one was chosen. "later" is a real answer and the default.
	if connection.Provider != "" && connection.Provider != "later" {
		if err := SaveConnection(r.Context(), connection); err != nil {
			w.Write([]byte(render(err.Error(), id, connection)))
			return
		}
	}

	// Create the admin account. auth.Create bootstraps the first account as
	// admin; promote explicitly too in case ADMIN is set to someone else.
	// SecretSet, because this password was typed into the form above by a
	// person. Without it /account tells the first admin of every new instance
	// that their account "signs in with Google or a passkey and has no password
	// you could type" — about the one account on the instance that was
	// definitely created by typing a password.
	if err := auth.Create(&auth.Account{
		ID: id, Name: id, Secret: secret, SecretSet: true, Created: time.Now(),
	}); err != nil {
		w.Write([]byte(render(err.Error(), id, connection)))
		return
	}
	if acc, err := auth.GetAccount(id); err == nil && !acc.Admin {
		acc.Admin = true
		auth.UpdateAccount(acc)
	}

	sess, err := auth.Login(id, secret)
	if err != nil {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	secure := r.Header.Get("X-Forwarded-Proto") == "https"
	http.SetCookie(w, &http.Cookie{
		Name: "session", Value: sess.Token, Path: "/", MaxAge: 2592000,
		Secure: secure, HttpOnly: true, SameSite: http.SameSiteLaxMode,
	})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func render(errMsg, username string, connection Connection) string {
	errHTML := ""
	if errMsg != "" {
		errHTML = `<p role="alert" class="text-error m-0 mb-3">` + html.EscapeString(errMsg) + `</p>`
	}
	body := `<div class="card form-col">
  <h1 class="m-0 mb-2">Welcome to Micro</h1>
  <p class="text-secondary m-0 mb-5">Create your administrator account to start using your workspace.</p>
  ` + errHTML + `
  <form class="form" method="POST" action="/setup">
    <label class="field-label">Username<input name="username" value="` + html.EscapeString(username) + `" autocomplete="username" minlength="4" maxlength="24" pattern="[a-z][a-z0-9_]{3,23}" aria-describedby="setup-username-help" required class="form-input w-full"></label>
    <small id="setup-username-help" class="text-muted">4–24 characters. Start with a letter; use lowercase letters, numbers or underscores.</small>
    <label class="field-label">Password<input name="password" type="password" autocomplete="new-password" minlength="6" aria-describedby="setup-password-help" required class="form-input w-full"></label>
    <small id="setup-password-help" class="text-muted">At least 6 characters.</small>

    <div data-ai-provider-form>
      <p class="text-muted text-sm">Mail, chat, apps and your inbox work without a model. Connect one here or later in Admin → Config.</p>
      ` + ConnectionFields(connection, true) + `
    </div>

    <button type="submit" class="btn w-full lead-15">Start Micro</button>
  </form>
  <p class="text-muted text-sm mt-4 m-0">Prefer the terminal? Run <code>mu setup</code>.</p>
</div>`
	return app.RenderHTML("Setup", "Set up your Micro instance", body, nil)
}
