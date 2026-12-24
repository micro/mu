package agent

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"mu/internal/auth"
	"mu/internal/origin"
	"mu/service/blog"
	"mu/service/events"
	"mu/service/images"
	"mu/service/video"
)

// The application owns headings, ordering, fallbacks and optional sections.
// Model strings are plain text: they cannot introduce headings or links.
func briefText(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	return strings.NewReplacer("\\", "\\\\", "*", "\\*", "_", "\\_", "[", "\\[", "]", "\\]", "#", "\\#", "<", "&lt;", ">", "&gt;", "`", "\\`", "!", "\\!", "|", "\\|").Replace(s)
}

type morningCard struct {
	Title, URL, Preview, Summary string
	Published                    time.Time
}

type morningFeed struct {
	post, image, video morningCard
}

const morningOverviewLimit = 256

func loadMorningFeed(owner string) morningFeed {
	var feed morningFeed
	base := origin.Self()
	prefs := auth.FeedSettings(owner)
	if !slices.Contains(prefs.Hidden, "blog") {
		if p := blog.LatestFor(owner); p != nil {
			feed.post = morningCard{Title: p.Title, URL: base + "/blog/post?id=" + url.QueryEscape(p.ID), Summary: blog.Excerpt(p.Content), Published: p.CreatedAt}
		}
	}
	if !slices.Contains(prefs.Hidden, "images") {
		if src, theme, ok := images.FeedImage(); ok {
			if strings.HasPrefix(src, "/") {
				src = base + src
			}
			feed.image = morningCard{Title: theme, URL: base + "/images", Preview: src}
		}
	}
	if !slices.Contains(prefs.Hidden, "video") {
		if v := video.FeedVideo(prefs.Video); v != nil {
			feed.video = morningCard{Title: v.Title, URL: base + "/video?id=" + url.QueryEscape(v.ID)}
			if thumb := video.ThumbURL(v.ID); thumb != "" {
				feed.video.Preview = base + thumb
			}
		}
	}
	return feed
}

// morningOverview is a factual fallback, not a second model call. It uses
// the same edition's supplied facts and never infers availability or urgency.
func morningOverview(c BriefContent, worldNews bool) string {
	var parts []string
	sentence := func(s string) string {
		s = strings.Join(strings.Fields(s), " ")
		if s != "" && !strings.HasSuffix(s, ".") && !strings.HasSuffix(s, "!") && !strings.HasSuffix(s, "?") {
			s += "."
		}
		return s
	}
	add := func(s string) bool {
		s = sentence(s)
		if s == "" || len([]rune(strings.Join(append(parts, s), " "))) > morningOverviewLimit {
			return false
		}
		parts = append(parts, s)
		return true
	}
	for _, item := range c.Day {
		if text := strings.TrimSpace(item.Text); text != "" && add("Upcoming: "+text) {
			break
		}
	}
	if worldNews {
		for _, item := range c.Headlines {
			title, detail := strings.TrimSpace(item.Title), strings.TrimSpace(item.Text)
			if title == "" || detail == "" {
				continue
			}
			if !add(sentence(title) + " " + sentence(detail)) {
				add(title)
			}
			if len(parts) >= 2 {
				break
			}
		}
	}
	if len(parts) < 2 {
		for _, item := range c.Markets {
			if item.Title != "" && item.Text != "" && add(item.Title+": "+item.Text) {
				break
			}
		}
	}
	return strings.Join(parts, " ")
}

func renderMorningBrief(c BriefContent, name string, e *events.Event, now time.Time, reminder string, plan bool) string {
	loc, err := time.LoadLocation(e.Zone)
	if err != nil {
		loc = time.UTC
	}
	greeting := "Good morning."
	if strings.TrimSpace(name) != "" {
		greeting = "Good morning, " + briefText(name) + "."
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n\nIt’s %s.", greeting, now.In(loc).Format("Monday, 2 January 2006"))
	if len(c.Weather) > 0 {
		if text := briefText(c.Weather[0].Text); text != "" {
			fmt.Fprintf(&b, "\n\n%s", text)
		}
	}
	b.WriteString("\n")
	seenSources := map[string]bool{}
	section := func(title string, items []BriefItem, limit int, fallback string) {
		count := 0
		for _, item := range items {
			text := briefText(item.Text)
			if text == "" {
				continue
			}
			if count == 0 {
				fmt.Fprintf(&b, "\n## %s\n\n", title)
			}
			label := briefText(item.Title)
			if label != "" {
				label = "**" + label + "**"
			} else {
				label, text = text, ""
			}
			u, err := url.Parse(item.URL)
			if item.Title != "" && err == nil && u.Hostname() != "" && (u.Scheme == "https" || u.Scheme == "http") && !strings.ContainsAny(item.URL, "\n\r<>") && !seenSources[u.String()] {
				seenSources[u.String()] = true
				label = "[" + label + "](<" + u.String() + ">)"
			}
			if text != "" {
				label += " — " + text
			}
			fmt.Fprintf(&b, "- %s\n", label)
			count++
			if count == limit {
				break
			}
		}
		if count == 0 && fallback != "" {
			fmt.Fprintf(&b, "\n## %s\n\n", title)
			b.WriteString(fallback + "\n")
		}
	}
	if strings.TrimSpace(c.Overview) == "" || len([]rune(strings.Join(strings.Fields(c.Overview), " "))) > morningOverviewLimit {
		c.Overview = morningOverview(c, BriefWorldNews(e))
	}
	if strings.TrimSpace(c.Overview) != "" || (plan && len(c.Priorities) > 0 && strings.TrimSpace(c.Priorities[0].Text) != "") {
		b.WriteString("\n## Brief\n")
	}
	if overview := briefText(c.Overview); overview != "" {
		fmt.Fprintf(&b, "\n%s\n", overview)
	}
	if plan && len(c.Priorities) > 0 {
		if text := briefText(c.Priorities[0].Text); text != "" {
			fmt.Fprintf(&b, "\n**One small step** — %s\n", text)
		}
	}
	section("Upcoming", c.Day, 8, "No calendar items were available. This may not include all your commitments.")
	if BriefWorldNews(e) {
		count := 0
		for _, item := range c.Headlines {
			title, detail := briefText(item.Title), briefText(item.Text)
			if title == "" && detail != "" {
				title, detail = detail, "" // backwards-compatible with an older brief item
			}
			if title == "" {
				continue
			}
			if count == 0 {
				b.WriteString("\n## Headlines\n")
			}
			u, err := url.Parse(item.URL)
			if err == nil && u.Hostname() != "" && (u.Scheme == "https" || u.Scheme == "http") && !strings.ContainsAny(item.URL, "\n\r<>") {
				title = "[" + title + "](<" + u.String() + ">)"
			}
			fmt.Fprintf(&b, "\n### %s\n", title)
			if detail != "" {
				fmt.Fprintf(&b, "\n%s\n", detail)
			}
			count++
			if count == 5 {
				break
			}
		}
	}
	section("Markets", c.Markets, 8, "")
	card := func(heading string, item morningCard) {
		if item.URL == "" {
			return
		}
		title := briefText(item.Title)
		if title == "" {
			title = heading
		}
		fmt.Fprintf(&b, "\n## %s\n\n[**%s**](<%s>)\n", heading, title, item.URL)
		if !item.Published.IsZero() {
			fmt.Fprintf(&b, "\nPublished %s.\n", item.Published.In(loc).Format("2 January 2006"))
		}
		if summary := briefText(item.Summary); summary != "" {
			fmt.Fprintf(&b, "\n%s\n", summary)
		}
		if u, err := url.Parse(item.Preview); err == nil && !strings.ContainsAny(item.Preview, "\n\r<>") &&
			((u.Host != "" && (u.Scheme == "https" || u.Scheme == "http")) || (strings.HasPrefix(item.Preview, "/") && !strings.HasPrefix(item.Preview, "//"))) {
			fmt.Fprintf(&b, "\n[![%s](<%s>)](<%s>)\n", title, u.String(), item.URL)
		}
	}
	card("Blog", c.feed.post)
	card("Image", c.feed.image)
	card("Video", c.feed.video)
	if reminder = strings.TrimSpace(reminder); reminder != "" {
		b.WriteString("\n" + reminder + "\n")
	}
	return strings.TrimSpace(b.String())
}
