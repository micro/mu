package agent

import (
	"html"
	"mu/internal/app"
	"mu/internal/auth"

	"net/http"
	"strings"
	"time"
)

func briefScheduleHTML(owner string, csrf ...string) string {
	if owner == "" {
		return ""
	}
	token := ""
	if len(csrf) > 0 {
		token = csrf[0]
	}
	return `<div class="page-stack">` + briefPeriodHTML(owner, token, "morning") + checkinHTML(owner, token) + momentHTML(owner, token) + `<p class="text-muted">Delivered to your Micro inbox at the times you choose. Your scheduled brief and optional Pro plan are included without using credits.</p></div>`
}

func briefPeriodHTML(owner, token, period string) string {
	clock, zone, repeat := "06:00", "", BriefFrequency(owner, "daily")
	status := "Not scheduled"
	if acc, err := auth.GetAccount(owner); err == nil && acc != nil {
		zone = acc.Zone
	}
	e := Brief(owner, period)
	if e != nil {
		zone, repeat = e.Zone, BriefFrequency(owner, e.Repeat)
		loc, err := time.LoadLocation(zone)
		if err != nil {
			loc = time.UTC
		}
		clock = e.When.In(loc).Format("15:04")
		status = strings.Title(repeat) + " at " + clock + " (" + zone + ")"
		if e.Paused {
			status = "Disabled"
		}
	}
	title := "Morning Brief"
	description := "A clear view of your day, useful headlines and a daily reminder."
	if repeat == "weekly" {
		description = "A little perspective on the week, with your commitments, useful headlines and a reminder."
	}
	if !briefEntitled(owner) {
		return `<section class="card page-stack"><h2>Morning Brief</h2><p>Your schedule, headlines and daily reminder, delivered when you choose.</p><p>A paid monthly plan is required. Existing schedule settings are kept.</p><a href="/pricing">Activate your assistant</a></section>`
	}
	var b strings.Builder
	b.WriteString(`<section id="` + period + `-brief" class="card page-stack"><h2>` + title + `</h2><p>` + description + `</p><div class="page-stack"><p class="text-muted">` + html.EscapeString(status) + `</p><form method="POST" action="/studio?view=workflows&amp;mode=updates" class="form">` + app.CSRFField(token) + `<input type="hidden" name="action" value="brief-schedule">`)
	selectField := func(name, title, value string, values ...string) {
		b.WriteString(`<label class="field-label">` + title + `<select class="form-input" name="` + name + `">`)
		for _, v := range values {
			selected := ""
			if v == value {
				selected = ` selected`
			}
			b.WriteString(`<option value="` + v + `"` + selected + `>` + strings.Title(v) + `</option>`)
		}
		b.WriteString(`</select></label>`)
	}
	b.WriteString(`<input type="hidden" name="period" value="` + period + `">`)
	b.WriteString(`<label class="field-label">Time<input class="form-input" type="time" name="clock" required value="` + clock + `"></label><label class="field-label">Timezone<input class="form-input" name="zone" data-local-timezone required placeholder="Europe/London" value="` + html.EscapeString(zone) + `"></label>`)
	selectField("repeat", "Frequency", repeat, "daily", "weekdays", "weekly")
	checked := ""
	if BriefWorldNews(e) {
		checked = " checked"
	}
	b.WriteString(`<input type="hidden" name="news_present" value="1"><label class="check-label"><input type="checkbox" name="include_world_news" value="1"` + checked + `> Include world news</label>`)
	if auth.Plan(owner) == "pro" {
		checkedPlan := ""
		if e != nil && e.Plan {
			checkedPlan = " checked"
		}
		b.WriteString(`<label class="check-label"><input type="checkbox" name="include_plan" value="1"` + checkedPlan + `> Include one small step</label><p class="text-sm text-muted">An optional action under five minutes, in one step, suited to very little energy. Nothing is added to your calendar automatically.</p>`)
	}
	b.WriteString(`<div class="form-actions"><button name="state" value="active">`)
	if e == nil {
		b.WriteString("Schedule")
	} else if e.Paused {
		b.WriteString("Enable")
	} else {
		b.WriteString("Save")
	}
	b.WriteString(`</button>`)
	if e != nil && !e.Paused {
		b.WriteString(`<button name="state" value="paused" class="btn-secondary">Disable</button>`)
	}
	b.WriteString(`</div></form></div></section>`)
	return b.String()
}

func briefScheduleHandler(w http.ResponseWriter, r *http.Request) {
	sess, _ := auth.TrySession(r)
	if sess == nil {
		http.Error(w, "Sign in to schedule a brief", http.StatusUnauthorized)
		return
	}
	if !auth.StrictCSRF(r) {
		http.Error(w, "Reload Scheduled and try again", http.StatusForbidden)
		return
	}
	state := r.FormValue("state")
	if state != "active" && state != "paused" {
		http.Error(w, "Invalid schedule action", http.StatusBadRequest)
		return
	}
	var news []bool
	if r.FormValue("news_present") == "1" {
		news = []bool{r.FormValue("include_world_news") == "1"}
	}
	err := scheduleBrief(sess.Account, r.FormValue("clock"), r.FormValue("zone"), r.FormValue("repeat"), r.FormValue("period"), state == "paused", false, news...)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := setBriefPlan(sess.Account, r.FormValue("include_plan") == "1"); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	http.Redirect(w, r, "/studio?view=workflows&mode=updates&event=brief", http.StatusSeeOther)
}
