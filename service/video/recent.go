package video

import (
	"html"
	"mu/internal/app"
	"mu/internal/auth"
	"net/http"
)

func recentOwner(r *http.Request) string {
	_, acc := auth.TrySession(r)
	if acc != nil {
		return "account:" + acc.ID
	}
	return "guest"
}

func recentVideos(r *http.Request) string {
	return `<section data-video-recent data-owner="` + html.EscapeString(recentOwner(r)) + `" hidden><div class="form-actions"><h2>Recently opened</h2><button type="button" data-video-clear>Clear history</button></div><p class="text-muted">Saved on this device.</p><div class="collection-list" data-video-recent-list></div></section>`
}

func recentVideo(r *http.Request, id, title, channel string) string {
	context := ""
	if _, acc := auth.TrySession(r); acc != nil {
		context = app.RecentContext(acc.ID) + app.RecentItem("service", "Video", "/video", "/video.png")
	}
	return context + `<div hidden data-video-opened data-owner="` + html.EscapeString(recentOwner(r)) + `" data-video-id="` + html.EscapeString(id) + `" data-title="` + html.EscapeString(title) + `" data-channel="` + html.EscapeString(channel) + `"></div>`
}
