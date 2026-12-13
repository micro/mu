package video

import (
	"fmt"
	"html"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"mu/internal/app"
	"mu/internal/auth"
)

// FeedChannels uses the same category keys as the shared video cache.
func FeedChannels() map[string]string {
	mutex.RLock()
	defer mutex.RUnlock()
	out := make(map[string]string, len(channels))
	for key, handle := range channels {
		out[key] = "@" + strings.TrimPrefix(handle, "@") + " · " + key
	}
	return out
}

func sourceForChannel(id string) string {
	if id == "" {
		return ""
	}
	mutex.RLock()
	defer mutex.RUnlock()
	for source, ch := range videos {
		if _, configured := channels[source]; !configured {
			continue
		}
		for _, item := range ch.Videos {
			if item != nil && item.ChannelID == id {
				return source
			}
		}
	}
	return ""
}

// FeedVideo follows the viewer's channel choices, including an empty selection.
func FeedVideo(sources []string) *Result {
	if len(sources) == 0 {
		if items := LatestVideos(1); len(items) > 0 {
			return items[0]
		}
		return nil
	}
	mutex.RLock()
	defer mutex.RUnlock()
	var latest *Result
	for _, source := range sources {
		for _, item := range videos[source].Videos {
			if suitable(item) && (latest == nil || item.Published.After(latest.Published)) {
				latest = item
			}
		}
	}
	return latest
}

func PersonalVideos(sources []string) string {
	latest := FeedVideo(sources)
	if latest == nil {
		return `<p class="text-muted">No recent videos from your selected channels.</p>`
	}
	return fmt.Sprintf(`<div class="thumbnail"><a href="/video?id=%s"><img src="%s" loading="lazy" alt=""><h3>%s</h3></a><div class="info">%s</div></div>`,
		url.QueryEscape(latest.ID), html.EscapeString(ThumbURL(latest.ID)), html.EscapeString(latest.Title), channelLink(latest.Channel, latest.ChannelID))
}

func followChannelControl(r *http.Request, id, videoID string) string {
	_, acc := auth.TrySession(r)
	source := sourceForChannel(id)
	if acc == nil || source == "" {
		return ""
	}
	action, label := "follow", "Follow channel"
	if slices.Contains(auth.FeedSettings(acc.ID).Video, source) {
		action, label = "unfollow", "Unfollow channel"
	}
	return fmt.Sprintf(`<form class="form-action" method="post" action="/video">%s<input type="hidden" name="feed_channel" value="%s"><input type="hidden" name="watch" value="%s"><button class="link-button" type="submit" name="feed_action" value="%s">%s</button></form>`,
		app.CSRFField(auth.CSRFToken(r)), html.EscapeString(id), html.EscapeString(videoID), action, label)
}

func saveChannelFollow(w http.ResponseWriter, r *http.Request, action string) {
	_, acc, err := auth.RequireSession(r)
	if err != nil {
		app.RedirectToLogin(w, r)
		return
	}
	if !auth.StrictCSRF(r) {
		http.Error(w, "Invalid form token", http.StatusForbidden)
		return
	}
	id := r.PostForm.Get("feed_channel")
	source := sourceForChannel(id)
	if source == "" || (action != "follow" && action != "unfollow") {
		app.BadRequest(w, r, "This channel is not available to follow")
		return
	}
	err = auth.UpdateFeedSettings(acc.ID, func(p *auth.FeedPreferences) {
		if action == "unfollow" {
			p.Video = slices.DeleteFunc(p.Video, func(value string) bool { return value == source })
		} else if !slices.Contains(p.Video, source) {
			p.Video = append(p.Video, source)
		}
	})
	if err != nil {
		app.Error(w, r, http.StatusInternalServerError, "Could not save your Feed")
		return
	}
	target := "/video?channel=" + url.QueryEscape(id)
	if watch := r.PostForm.Get("watch"); watch != "" {
		target = "/video?id=" + url.QueryEscape(watch)
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}
