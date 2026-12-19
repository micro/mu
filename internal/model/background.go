package model

import (
	"fmt"
	"mu/internal/origin"
	"mu/internal/settings"
	"net/url"
	"strings"
)

// BackgroundEnabled is false: other automatic content producers remain disabled.
// The short cached Home brief and personal brief schedules are separate.
// Retained as the common guard for automatic content producers.
func BackgroundEnabled() bool { return false }

// BlogEnabled enables only shared blog generation, not other background agents.
func BlogEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(settings.Get("BLOG_DIGESTS"))) {
	case "off", "false", "no", "0":
		return false
	}
	return true
}

// SocialEnabled is independent of blog generation and the old network
// watcher. Hosted Micro runs the bounded editor by default; self-hosted
// operators must opt in to these additional model calls.
func SocialEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(settings.Get("SOCIAL_UPDATES"))) {
	case "on", "true", "yes", "1":
		return true
	case "off", "false", "no", "0":
		return false
	}
	u, err := url.Parse(origin.Self())
	return err == nil && strings.EqualFold(u.Hostname(), "micro.mu")
}

// Moderation is independent from content generation. Hosted Micro enables
// bounded public review; self-hosted instances can opt in.
func ModerationEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(settings.Get("MODBOT_ENABLED"))) {
	case "on", "true", "yes", "1":
		return true
	case "off", "false", "no", "0":
		return false
	}
	u, err := url.Parse(origin.Self())
	return err == nil && strings.EqualFold(u.Hostname(), "micro.mu")
}

func checkBackground(caller string) error {
	switch caller {
	case "modbot":
		if !ModerationEnabled() {
			return fmt.Errorf("Modbot AI review is disabled")
		}
		return nil
	case "social-update", "social-update-review":
		if !SocialEnabled() {
			return fmt.Errorf("social editorial updates are disabled")
		}
		return nil
	case "daily-digest", "opinion-generate", "publication-review":
		if !BlogEnabled() {
			return fmt.Errorf("blog digests are disabled")
		}
		return nil
	case "arrival-gate", "agent.compact", "moderate", "flagged", "social-judge", "news-sentiment", "article-summary", "auto-tag-post", "auto-tag-note", "topic-summary", "topic-generation":
		if !BackgroundEnabled() {
			return fmt.Errorf("automatic AI processing is disabled")
		}
	}
	return nil
}
