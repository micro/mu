package banking

import (
	"fmt"
	"html"
	"io"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/service"
	pb "mu/proto/service/banking/v1"
	"net/http"
	"net/url"
	"strings"
)

func Handler(w http.ResponseWriter, r *http.Request) {
	_, a, err := auth.RequireSession(r)
	if err != nil {
		app.RedirectToLogin(w, r)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	ctx := service.WithAccount(r.Context(), a.ID)
	svc := Server{}
	if r.Method == http.MethodPost {
		r.Body = http.MaxBytesReader(w, r.Body, maxCSV+16384)
		if r.ParseMultipartForm(maxCSV+16384) != nil {
			app.BadRequest(w, r, "Select a CSV up to 512 KiB")
			return
		}
		defer r.MultipartForm.RemoveAll()
		if !auth.StrictCSRF(r) {
			app.Forbidden(w, r, "Reload Banking and try again")
			return
		}
		f, _, err := r.FormFile("statement")
		if err != nil {
			app.BadRequest(w, r, "Choose a statement")
			return
		}
		defer f.Close()
		raw, err := io.ReadAll(io.LimitReader(f, maxCSV+1))
		if err != nil {
			app.BadRequest(w, r, "Cannot read statement")
			return
		}
		var acc pb.Account
		if err = svc.Import(ctx, &pb.ImportRequest{Name: strings.TrimSpace(r.PostFormValue("name")), Csv: string(raw)}, &acc); err != nil {
			app.BadRequest(w, r, err.Error())
			return
		}
		http.Redirect(w, r, "/banking?id="+url.QueryEscape(acc.Id), http.StatusSeeOther)
		return
	}
	if r.Method != http.MethodGet {
		app.MethodNotAllowed(w, r)
		return
	}
	auth.SetCSRFCookie(w, r)
	var body strings.Builder
	body.WriteString(`<div class="page-stack">`)
	if id := r.URL.Query().Get("id"); id != "" {
		rows, b, err := read(ctx, id)
		if err != nil {
			app.NotFound(w, r, "Statement unavailable")
			return
		}
		body.WriteString(`<a href="/banking">All statements</a><section class="record-card section-stack"><h2>Statement · GBP</h2>`)
		if b.Closing != "" {
			fmt.Fprintf(&body, "<p>Closing balance on %s · £%s</p>", b.Date, b.Closing)
		}
		var totals pb.SummaryResponse
		summarize(rows, &totals)
		fmt.Fprintf(&body, "<p>Money out £%s · Money in £%s</p>", totals.Spent, totals.Received)
		fmt.Fprintf(&body, "<p>%d transactions</p>", len(rows))
		for i := len(rows) - 1; i >= 0; i-- {
			t := rows[i]
			fmt.Fprintf(&body, `<div class="list-row"><span class="grow">%s<br><small>%s</small></span><strong>£%s</strong></div>`, html.EscapeString(t.Description), t.Date, t.Amount)
		}
		body.WriteString("</section>")
	} else {
		var list pb.AccountsResponse
		if err := svc.Accounts(ctx, &pb.AccountsRequest{}, &list); err != nil {
			app.Forbidden(w, r, "Account unavailable")
			return
		}
		for _, acc := range list.Accounts {
			fmt.Fprintf(&body, `<a class="list-row" href="/banking?id=%s">%s</a>`, url.QueryEscape(acc.Id), html.EscapeString(acc.Name))
		}
		body.WriteString(`<section class="record-card section-stack"><h2>Import a statement</h2>
 <p>Each import saves a separate private CSV in <a href="/files">Files</a>. Delete it there to remove it. No bank connection or payments.</p>
 <p>GBP only, oldest first, up to 512 KiB. Use negative amounts for spending. The balance column is optional.</p>
 <pre>date,description,amount,balance
2026-12-01,Train,-4.50,125.50</pre>
 <form method="post" action="/banking" enctype="multipart/form-data" class="form">` + app.CSRFField(auth.CSRFToken(r)) + `<label>Statement name<input name="name" required maxlength="48" placeholder="Current December"></label><label>CSV file<input type="file" name="statement" accept=".csv,text/csv" required></label><button>Import statement</button></form></section>`)
	}
	app.Respond(w, r, app.Response{Title: "Banking", HTML: body.String() + "</div>"})
}
