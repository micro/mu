package studio

import (
	"context"
	"fmt"
	"html"
	"strings"

	"mu/internal/service"
	"mu/service/apps"
	"mu/service/web"
)

func projectActivity(ctx context.Context, owner, slug string) string {
	var report apps.DiagnosticsResponse
	if err := (apps.Server{}).Diagnostics(service.WithAccount(ctx, owner), &apps.AppReadRequest{Slug: slug}, &report); err != nil {
		return "<p>Project activity unavailable.</p>"
	}
	var b strings.Builder
	b.WriteString(`<section class="record-card section-stack"><h2>Activity</h2>`)
	if apps.ProjectReferences(owner, slug, "web.jobs") {
		b.WriteString("<h3>Shared employer index</h3><p>" + html.EscapeString(web.JobIndexStatus()) + "</p><p>Refreshes every six hours after the first successful scan. All job searches share this index.</p>")
	}
	fmt.Fprintf(&b, "<h3>Your app sessions</h3><p>Version %d · Errors reported in the past hour (up to 20)</p>", report.Version)
	if len(report.Errors) == 0 {
		b.WriteString("<p>No errors reported from your sessions.</p>")
	}
	for _, event := range report.Errors {
		fmt.Fprintf(&b, "<p>%s · %s</p>", event.At.UTC().Format("15:04 UTC"), html.EscapeString(event.Kind))
	}
	return b.String() + "</section>"
}
