package mail

import (
	"html/template"
	"mu/internal/app"
	"mu/internal/auth"
	"net/http"
	"sort"
	"strings"
)

type zeroPage struct {
	Count       int
	Current     MessageView
	Next, Token string
}

// Copy only the selected body and never expose transport metadata.
func unreadPage(owner, id string) zeroPage {
	mutex.RLock()
	defer mutex.RUnlock()
	var queue []*Message
	for _, m := range messages {
		if owner != "" && m.ToID == owner && !m.Read && !m.Spam {
			queue = append(queue, m)
		}
	}
	sort.SliceStable(queue, func(i, j int) bool { return queue[i].CreatedAt.Before(queue[j].CreatedAt) })
	p := zeroPage{Count: len(queue)}
	if p.Count == 0 {
		return p
	}
	index := 0
	for i, m := range queue {
		if m.ID == id {
			index = i
			break
		}
	}
	p.Current = record(queue[index], true)
	if p.Count > 1 {
		p.Next = queue[(index+1)%p.Count].ID
	}
	return p
}

var zeroTemplate = template.Must(template.New("zero").Parse(`<div class="page-stack">
<nav class="form-actions"><a href="/mail">All mail</a><a class="btn btn-quiet" href="/mail?compose=true">Compose</a></nav>
<section class="record-card page-stack">
{{if .Count}}
<strong>{{.Count}} unread</strong>
<div><h2>{{or .Current.Subject "(No subject)"}}</h2>{{.Current.From}} · {{.Current.Created.Format "2 Jan 2006, 15:04 MST"}}</div>
<form method="post" action="/mail/zero" class="form-actions">
<input type="hidden" name="_csrf" value="{{.Token}}">
<input type="hidden" name="id" value="{{.Current.ID}}">
<button class="btn">Mark read &amp; next</button>
{{if .Next}}<a class="btn btn-quiet" href="/mail/zero?id={{.Next}}">Skip</a>{{end}}
<a href="/mail?id={{.Current.ID}}">Open &amp; reply</a>
</form>
<div class="zero-body">{{.Current.Body}}</div>
{{if .Current.AttachmentName}}<a href="/mail?id={{.Current.ID}}">View attachment · {{.Current.AttachmentName}}</a>{{end}}
{{else}}<h2>All caught up</h2><p>No unread messages in your Micro inbox.</p>{{end}}
</section></div>`))

func ZeroHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	_, acc, err := auth.RequireSession(r)
	if err != nil {
		app.Unauthorized(w, r)
		return
	}
	switch r.Method {
	case http.MethodPost:
		id := r.PostFormValue("id")
		if !auth.StrictCSRF(r) {
			http.Error(w, "Invalid form token", 403)
			return
		}
		if id == "" {
			http.Error(w, "Missing message", 400)
			return
		}
		if _, err := markRead(acc.ID, []string{id}, false); err != nil {
			http.Error(w, "Could not mark message read", 400)
			return
		}
		http.Redirect(w, r, "/mail/zero", http.StatusSeeOther)
	case http.MethodGet:
		p := unreadPage(acc.ID, r.URL.Query().Get("id"))
		auth.SetCSRFCookie(w, r)
		p.Token = auth.CSRFToken(r)
		var out strings.Builder
		if err := zeroTemplate.Execute(&out, p); err != nil {
			http.Error(w, "Cannot display mail", 500)
			return
		}
		app.Respond(w, r, app.Response{Title: "Inbox Zero", HTML: out.String()})
	default:
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "Method not allowed", 405)
	}
}
