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
	Title, URL, Preview string
}

type morningFeed struct {
	post, image, video morningCard
}

func loadMorningFeed(owner string) morningFeed {
	var feed morningFeed
	base := origin.Self()
	prefs := auth.FeedSettings(owner)
	if !slices.Contains(prefs.Hidden, "blog") {
		if p := blog.LatestFor(owner); p != nil {
			feed.post = morningCard{Title: p.Title, URL: base + "/blog/post?id=" + url.QueryEscape(p.ID)}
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
	fmt.Fprintf(&b, "%s\n\n%s\n", greeting, now.In(loc).Format("Monday, 2 January 2006"))
	var sources []string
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
			u, err := url.Parse(item.URL)
			if err == nil && u.Host != "" && (u.Scheme == "https" || u.Scheme == "http") && !strings.ContainsAny(item.URL, "\n\r<>") {
				if !seenSources[u.String()] {
					seenSources[u.String()] = true
					label := title
					if item.Title != "" {
						label = item.Title
					}
					sources = append(sources, "["+briefText(label+" · "+u.Hostname())+"](<"+u.String()+">)")
				}
			}
			if label := briefText(item.Title); label != "" {
				text = "**" + label + "** — " + text
			} else if title == "Headlines" {
				text = "**" + text + "**"
			}
			fmt.Fprintf(&b, "- %s\n", text)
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
	b.WriteString("\n## Brief\n")
	start := b.Len()
	if overview := briefText(c.Overview); overview != "" {
		fmt.Fprintf(&b, "\n%s\n", overview)
	}
	if len(c.Weather) > 0 {
		if text := briefText(c.Weather[0].Text); text != "" {
			fmt.Fprintf(&b, "\n**Weather** — %s\n", text)
		}
	}
	if plan && len(c.Priorities) > 0 {
		if text := briefText(c.Priorities[0].Text); text != "" {
			fmt.Fprintf(&b, "\n**One small step** — %s\n", text)
		}
	}
	if reminder != "" {
		b.WriteString("\n" + reminder + "\n")
	}
	if b.Len() == start {
		b.WriteString("\nNo summary was available today.\n")
	}
	section("Upcoming", c.Day, 8, "No calendar items were available. This may not include all your commitments.")
	if BriefWorldNews(e) {
		section("Headlines", c.Headlines, 5, "")
	}
	section("Markets", c.Markets, 8, "")
	if len(sources) > 0 {
		b.WriteString("\nSources: " + strings.Join(sources, " · ") + "\n")
	}
	card := func(heading string, item morningCard) {
		if item.URL == "" {
			return
		}
		title := briefText(item.Title)
		if title == "" {
			title = heading
		}
		fmt.Fprintf(&b, "\n## %s\n\n", heading)
		if u, err := url.Parse(item.Preview); err == nil && !strings.ContainsAny(item.Preview, "\n\r<>") &&
			((u.Host != "" && (u.Scheme == "https" || u.Scheme == "http")) || (strings.HasPrefix(item.Preview, "/") && !strings.HasPrefix(item.Preview, "//"))) {
			fmt.Fprintf(&b, "[![%s](<%s>)](<%s>)\n\n", title, u.String(), item.URL)
		}
		fmt.Fprintf(&b, "[%s](<%s>)\n", title, item.URL)
	}
	card("Blog", c.feed.post)
	card("Image", c.feed.image)
	card("Video", c.feed.video)
	return strings.TrimSpace(b.String())
}
