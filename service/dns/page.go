package dns

import (
	"fmt"
	"html"
	"net/http"
	"slices"
	"strings"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/resolver"
	"mu/internal/service"
)

// Handler keeps queried names out of URLs and uses the same account-bound
// service call as chat. Opening the page never submits a query.
func Handler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		app.MethodNotAllowed(w, r)
		return
	}
	_, acc, err := auth.RequireSession(r)
	if err != nil {
		app.RedirectToLogin(w, r)
		return
	}
	if auth.TokenFromRequest(r) != nil || r.Header.Get("Authorization") != "" || r.Header.Get("X-Micro-Token") != "" {
		app.Forbidden(w, r, "Use a browser session for DNS lookups.")
		return
	}
	auth.SetCSRFCookie(w, r)
	req := LookupRequest{Type: "A"}
	var result string
	if r.Method == http.MethodPost {
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		if r.ParseForm() != nil || !auth.StrictCSRF(r) {
			app.Forbidden(w, r, "Refresh DNS and try again.")
			return
		}
		req.Name = strings.TrimSpace(r.PostForm.Get("name"))
		req.Type = strings.ToUpper(r.PostForm.Get("type"))
		switch {
		case !slices.Contains(resolver.Types, req.Type):
			result = app.Problem("Select a supported record type.")
		case !ValidName(req.Name):
			result = app.Problem("Enter a domain such as example.org without a URL scheme or path.")
		default:
			var rsp LookupResponse
			ctx := service.WithAccount(r.Context(), acc.ID)
			if err := service.Call(ctx, "dns", "Server.Lookup", &req, &rsp); err != nil {
				result = app.Problem("DNS lookup failed. Try again later.")
			} else {
				result = answers(rsp)
			}
		}
	}
	app.Respond(w, r, app.Response{Title: "DNS", Description: Spec.Description, HTML: page(auth.CSRFToken(r), req, result)})
}

func page(csrf string, req LookupRequest, result string) string {
	var b strings.Builder
	b.WriteString(`<div class="w-760 page-stack"><form method="post" action="/dns" class="form lookup-form dns-lookup">` + app.CSRFField(csrf))
	b.WriteString(`<label class="field-label">Domain<input type="text" name="name" inputmode="url" autocapitalize="none" autocorrect="off" spellcheck="false" placeholder="example.org" maxlength="254" required value="` + html.EscapeString(req.Name) + `"></label><label class="field-label">Record type<select name="type">`)
	for _, t := range resolver.Types {
		b.WriteString(`<option value="` + t + `"`)
		if t == req.Type {
			b.WriteString(" selected")
		}
		b.WriteString(">" + t + "</option>")
	}
	b.WriteString(`</select></label><button type="submit">Look up</button></form>` + result + `</div>`)
	return b.String()
}

func answers(r LookupResponse) string {
	name, typ := html.EscapeString(r.Name), html.EscapeString(r.Type)
	switch r.Status {
	case "NXDOMAIN":
		return `<p class="breakable dns-empty">` + name + ` does not exist (NXDOMAIN).</p>`
	case "NODATA":
		return `<p class="breakable dns-empty">No ` + typ + ` records found for ` + name + `.</p>`
	case "NOERROR":
	default:
		return app.Problem("DNS lookup failed. Try again later.")
	}
	var b strings.Builder
	b.WriteString(`<section class="compact-list dns-answers" aria-label="DNS answers">`)
	for _, rr := range r.Records {
		fmt.Fprintf(&b, `<div class="card"><div class="metadata-row breakable"><strong>%s</strong><span>%s</span><span>TTL %d s</span></div><div class="breakable">%s</div></div>`, html.EscapeString(rr.Type), html.EscapeString(rr.Name), rr.TTL, html.EscapeString(rr.Value))
	}
	b.WriteString("</section>")
	return b.String()
}
