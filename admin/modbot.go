package admin

import (
	"fmt"
	"html"
	"net/http"
	"sort"
	"strings"

	"mu/agent/modbot"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/event"
)

func modbotQueueHTML(r *http.Request) string {
	_, detail := modbot.Status()
	_, list, err := modbot.Snapshot()
	if err != nil {
		return `<p class="text-muted">Modbot review queue unavailable.</p>`
	}
	var b strings.Builder
	b.WriteString(`<section class="page-stack"><h2>Review queue</h2><p class="text-muted">` + html.EscapeString(detail) + `</p><p>Only public submissions and reports are reviewed. Hidden content is reversible; private workspaces are not reviewed.</p>`)
	ref := strings.TrimSpace(r.URL.Query().Get("reference"))
	b.WriteString(`<form method="get" action="/admin/flagged" class="search-bar"><input type="search" name="reference" aria-label="Publication reference" placeholder="Publication reference" value="` + html.EscapeString(ref) + `"><button type="submit">Find</button></form>`)
	view := r.URL.Query().Get("review")
	if view != "backlog" && view != "new" {
		view = "operator"
	}
	b.WriteString(app.ViewNavigation("Review queue", view, []app.ViewLink{
		{Key: "operator", Label: "Needs operator", URL: "/admin/flagged"},
		{Key: "new", Label: "Awaiting review", URL: "/admin/flagged?review=new"},
		{Key: "backlog", Label: "Historical backlog", URL: "/admin/flagged?review=backlog"},
	}, false))
	return b.String() + reviewRows(r, list, view, ref, modbot.Publication) + `</section>`
}

func reviewRows(r *http.Request, list []modbot.Review, view, ref string, lookup func(string, string) (event.PublicationContent, bool)) string {
	var b strings.Builder
	sort.SliceStable(list, func(i, j int) bool {
		// Appeals need a human decision before other operator review.
		if list[i].Appealed != list[j].Appealed {
			return list[i].Appealed
		}
		return list[i].Priority() < list[j].Priority()
	})
	n := 0
	for _, v := range list {
		operator := v.Status == "manual" || v.Status == "notice_failed"
		pending := v.Status == "pending"
		if ref != "" {
			if v.ID != ref {
				continue
			}
		} else if view == "operator" && !operator || view == "new" && (!pending || v.Historical()) || view == "backlog" && !v.Historical() {
			continue
		}
		c, ok := lookup(v.Kind, v.ID)
		if !ok || c.Owner != v.Owner || c.Revision != v.Revision {
			continue
		}
		if n >= 30 {
			b.WriteString(`<p class="text-muted">More reviews remain in the queue.</p>`)
			break
		}
		n++
		title := c.Title
		if title == "" {
			title = v.Kind
		}
		text := []rune(c.Text)
		if len(text) > 300 {
			text = text[:300]
		}
		state := fmt.Sprintf("%s · Reference %s · Author %s · %s", v.Status, v.ID, c.Owner, v.Verdict)
		if !c.CreatedAt.IsZero() {
			state += " · Created " + c.CreatedAt.UTC().Format("2 Jan 2006 15:04 UTC")
		}
		if v.Origin != "" {
			state += " · " + v.Origin
		}
		if v.NoticeStatus != "" {
			state += " · Notice " + v.NoticeStatus
		}
		if v.Appealed {
			state += " · author requested human review"
		}
		if !operator && !pending {
			fmt.Fprintf(&b, `<div class="card page-stack"><h3>%s</h3><p class="text-muted">%s · %s</p><p class="whitespace-pre-wrap">%s</p></div>`, html.EscapeString(title), html.EscapeString(v.Kind), html.EscapeString(state), html.EscapeString(string(text)))
			continue
		}
		buttons := `<button class="btn" name="action" value="modbot_approve">Approve</button><button class="btn" name="action" value="modbot_hide">Hide</button>`
		if v.Status == "notice_failed" {
			buttons = `<button class="btn" name="action" value="modbot_hide">Retry notice</button>`
		}
		fmt.Fprintf(&b, `<div class="card page-stack"><h3>%s</h3><p class="text-muted">%s · %s</p><p class="whitespace-pre-wrap">%s</p><form method="POST" action="/admin/flagged" class="form-actions">%s<input type="hidden" name="key" value="%s"><input type="hidden" name="type" value="%s"><input type="hidden" name="id" value="%s">%s</form></div>`, html.EscapeString(title), html.EscapeString(v.Kind), html.EscapeString(state), html.EscapeString(string(text)), app.CSRFField(auth.CSRFToken(r)), html.EscapeString(v.Key), html.EscapeString(v.Kind), html.EscapeString(v.ID), buttons)
	}
	if n == 0 {
		b.WriteString(`<p class="text-muted">No reviews in this view.</p>`)
	}
	return b.String()
}
