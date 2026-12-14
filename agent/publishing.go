package agent

import (
	"errors"
	"html"
	"net/http"
	"net/url"
	"strconv"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/origin"
	"mu/internal/pay"
)

func publishingURL(id string) string {
	return "/agent/new?id=" + url.QueryEscape(id) + "&view=publishing"
}

// publishingPage is reached after NewAgentHandler's operator check. Keep the
// profile and billing forms independent, including for private agents.
func publishingPage(w http.ResponseWriter, r *http.Request, owner string) {
	w.Header().Set("Cache-Control", "private, no-store")
	if auth.TokenFromRequest(r) != nil {
		http.Error(w, "Use your signed-in account", http.StatusForbidden)
		return
	}
	a := For(owner, r.URL.Query().Get("id"))
	if a == nil {
		http.NotFound(w, r)
		return
	}
	switch r.Method {
	case http.MethodPost:
		if !auth.StrictCSRF(r) {
			http.Error(w, "Reload publishing settings and try again.", http.StatusForbidden)
			return
		}
		var err error
		switch r.PostFormValue("section") {
		case "profile":
			err = SetLinks(owner, a.ID, r.PostFormValue("website"), r.PostFormValue("booking_url"))
			if err == nil {
				err = SetProfile(owner, a.ID, r.PostFormValue("profile_public") == "true")
			}
		case "sessions":
			var policy *pay.Policy
			policy, err = sessionPolicy(r, a)
			if err == nil {
				err = SetPay(owner, a.ID, policy)
			}
		default:
			err = errors.New("unknown publishing section")
		}
		if err != nil {
			app.BadRequest(w, r, err.Error())
			return
		}
		http.Redirect(w, r, publishingURL(a.ID)+"&saved=1", http.StatusSeeOther)
		return
	case http.MethodGet:
		auth.SetCSRFCookie(w, r)
	default:
		app.MethodNotAllowed(w, r)
		return
	}

	checked, status := "", ""
	if a.ProfilePublic {
		checked = " checked"
	}
	if r.URL.Query().Get("saved") == "1" {
		status = `<p role="status">Changes saved.</p>`
	}
	form := `<form class="form" method="post" action="` + html.EscapeString(publishingURL(a.ID)) + `">` + app.CSRFField(auth.CSRFToken(r))
	address := html.EscapeString(Path(owner, a.ID))
	body := `<div class="page-col section-stack"><a href="/agent/new?id=` + url.QueryEscape(a.ID) + `">Edit ` + html.EscapeString(a.Name) + `</a>` + status +
		form + `<fieldset><legend>Public profile</legend><p><a href="` + address + `">` + address + `</a></p>
<label><input type="checkbox" id="b-profile" name="profile_public" value="true"` + checked + `> Show this agent’s name, description, public links and session price</label>` +
		profileLinksForm(owner, a.ID) + `</fieldset><div class="form-actions"><button class="btn" name="section" value="profile">Save profile</button></div></form>` +
		appSettingsLink(owner, a.ID) +
		form + payForm(owner, a.ID) + `<div class="form-actions"><button class="btn" name="section" value="sessions">Save session settings</button></div></form></div>`
	app.Respond(w, r, app.Response{Title: "Publishing", HTML: body})
}

// Keep the existing agent API and publishing form on one validation path.
func sessionPolicy(r *http.Request, existing *Agent) (*pay.Policy, error) {
	price, _ := strconv.Atoi(r.PostFormValue("pay_price"))
	minutes, _ := strconv.Atoi(r.PostFormValue("pay_minutes"))
	if price < 0 || price > 100000 || minutes < 0 || minutes > 1440 {
		return nil, errors.New("invalid price or duration")
	}
	p := &pay.Policy{
		Enabled:   r.PostFormValue("pay_enabled") == "true",
		Price:     int32(price),
		Currency:  r.PostFormValue("pay_currency"),
		Minutes:   int32(minutes),
		ReturnUrl: r.PostFormValue("pay_return"),
		NotifyUrl: r.PostFormValue("pay_notify"),
	}
	if p.ReturnUrl == "" && existing != nil {
		p.ReturnUrl = origin.URL(r) + appPath(existing)
	}
	return p, pay.Validate(p)
}
