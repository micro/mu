package studio

import (
	"context"
	"fmt"
	"html"
	"strings"
	"time"

	"mu/internal/service"
	"mu/service/apps"
	"mu/service/video"
	"mu/service/web"
)

func videoSourceStatus(owner, slug string) string {
	if !apps.ProjectReferences(owner, slug, "video.list") {
		return ""
	}
	return videoPublicationStatus(video.LatestVideos(1))
}

func videoPublicationStatus(items []*video.Result) string {
	if len(items) == 0 || items[0] == nil || items[0].Published.IsZero() {
		return "No publication time available from the shared video cache."
	}
	return "Newest video across all cached channels published " + items[0].Published.UTC().Format(time.RFC3339) + ". The app may filter videos. Its last refresh time is unknown."
}

func projectActivity(ctx context.Context, owner, slug string) string {
	var report apps.DiagnosticsResponse
	if err := (apps.Server{}).Diagnostics(service.WithAccount(ctx, owner), &apps.AppReadRequest{Slug: slug}, &report); err != nil {
		return "<p>Project activity unavailable.</p>"
	}
	var b strings.Builder
	b.WriteString(`<section class="record-card section-stack"><h2>Activity</h2>`)
	if status := videoSourceStatus(owner, slug); status != "" {
		b.WriteString("<h3>Shared video source</h3><p>" + html.EscapeString(status) + "</p>")
	}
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
