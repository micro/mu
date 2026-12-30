package agent

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"

	"golang.org/x/net/html"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/origin"
	"mu/service/blog"
	"mu/service/events"
)

func eveningDigest(ctx context.Context, e *events.Event, at time.Time, name string) (string, error) {
	zone, err := time.LoadLocation(e.Zone)
	if err != nil {
		zone = time.UTC
	}
	at = at.In(zone)
	tomorrow := time.Date(at.Year(), at.Month(), at.Day()+1, 0, 0, 0, 0, zone)
	end := tomorrow.AddDate(0, 0, 1)

	// Read connected calendars afresh, independently of the Home page cache.
	// If the provider is slow, the digest still delivers local calendar entries.
	local := eveningOccurrences(events.Upcoming(e.Owner), tomorrow, end)
	fetchCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	result := make(chan []events.External, 1)
	go func() {
		result <- events.ExternalEvents(e.Owner, tomorrow, end, 30)
	}()
	var external []events.External
	select {
	case external = <-result:
	case <-fetchCtx.Done():
	}
	agenda := briefAgendaLines(local, external, tomorrow, end, true)
	return renderEveningDigest(blog.PostsByAuthorID(auth.MicroID, "Micro"), e.Prompt, at, name, agenda)
}

// Local recurring events store their next occurrence, which may still be this
// evening. Project tomorrow's occurrences without touching the scheduler.
func eveningOccurrences(upcoming []*events.Event, from, to time.Time) []*events.Event {
	var result []*events.Event
	for _, e := range upcoming {
		if e == nil || e.Kind != "" || e.Prompt != "" || e.Fired || e.Paused {
			continue
		}
		start := e.When
		if zone, err := time.LoadLocation(e.Zone); e.Zone != "" && err == nil {
			start = start.In(zone)
		}
		if start.Before(from) && !start.Add(e.Length()).After(from) {
			next, ok := events.NextTime(start, e.Repeat, from.Add(-time.Nanosecond))
			if !ok {
				continue
			}
			start = next
		}
		for count := 0; count < 30 && start.Before(to); count++ {
			copy := *e
			copy.When = start
			result = append(result, &copy)
			next, ok := events.NextTime(start, e.Repeat, start)
			if !ok || !next.After(start) {
				break
			}
			start = next
		}
	}
	return result
}

func digestTag(tags, want string) bool {
	for _, tag := range strings.Split(tags, ",") {
		if strings.EqualFold(strings.TrimSpace(tag), want) {
			return true
		}
	}
	return false
}

// Delivery uses the private calendar and shared public posts; it never launches per-reader research.
func renderEveningDigest(posts []*blog.Post, topic string, at time.Time, name string, agenda []string) (string, error) {
	posts = append([]*blog.Post(nil), posts...)
	sort.SliceStable(posts, func(i, j int) bool { return posts[i].CreatedAt.After(posts[j].CreatedAt) })
	var roundup *blog.Post
	var reading []*blog.Post
	seen := map[string]bool{}
	for _, p := range posts {
		if p.Private || p.AuthorID != auth.MicroID || p.CreatedAt.After(at) || p.CreatedAt.In(at.Location()).Format("2006-01-02") != at.Format("2006-01-02") || strings.TrimSpace(p.Content) == "" {
			continue
		}
		if topic == "" && roundup == nil && digestTag(p.Tags, "digest") {
			roundup = p
			continue
		}
		if !digestTag(p.Tags, "opinion") || (topic != "" && !digestTag(p.Tags, topic)) {
			continue
		}
		// Keep one current piece per topic rather than repeating the same subject.
		key := strings.ToLower(p.Tags)
		if seen[key] {
			continue
		}
		seen[key] = true
		if len(reading) < 4 {
			reading = append(reading, p)
		}
	}
	var b strings.Builder
	b.WriteString(at.Format("Monday, 2 January 2006") + "\n\n")
	greeting := "Good evening."
	if name = briefText(name); name != "" {
		greeting = "Good evening, " + name + "."
	}
	b.WriteString(greeting)
	switch {
	case len(agenda) == 1:
		b.WriteString(" There’s one event visible for tomorrow.")
	case len(agenda) >= 20:
		b.WriteString(" There are several events visible for tomorrow.")
	case len(agenda) > 1:
		fmt.Fprintf(&b, " There are %d events visible for tomorrow.", len(agenda))
	}
	b.WriteString("\n\n")
	// Reuse complete excerpts from this edition. Keep their links below
	// without printing the lead twice or paying for another model call.
	var lead []string
	addLead := func(text string) {
		if text == "" || len(lead) == 2 || len([]rune(strings.Join(append(lead, text), " "))) > 360 {
			return
		}
		for _, part := range lead {
			if part == text {
				return
			}
		}
		lead = append(lead, text)
	}
	if roundup != nil {
		addLead(digestParagraph(strings.SplitN(roundup.Content, "<details", 2)[0]))
	}
	for _, post := range reading {
		addLead(digestParagraph(post.Content))
	}
	if len(lead) > 0 {
		b.WriteString("## Brief\n\n" + strings.Join(lead, " ") + "\n\n")
	}
	b.WriteString("## Tomorrow — " + at.AddDate(0, 0, 1).Format("Monday, 2 January") + "\n\n")
	if len(agenda) == 0 {
		b.WriteString("No events are visible in your calendar for tomorrow.\n\n")
	} else {
		for i, line := range agenda {
			if i == 6 {
				break
			}
			b.WriteString("- " + briefText(line) + "\n")
		}
		b.WriteString("\n")
	}
	calendarLabel := "View calendar"
	if len(agenda) > 6 {
		calendarLabel = "View more events"
	}
	b.WriteString("[" + calendarLabel + "](" + origin.Self() + "/events)\n\n")
	if roundup != nil {
		b.WriteString("## World roundup\n\nPublished " + roundup.CreatedAt.In(at.Location()).Format("Monday 2 January, 15:04 MST") + ".\n\n")
		count := 0
		for _, paragraph := range strings.Split(strings.ReplaceAll(strings.SplitN(roundup.Content, "<details", 2)[0], "\r\n", "\n"), "\n\n") {
			paragraph = strings.TrimSpace(paragraph)
			if paragraph == "" || strings.HasPrefix(paragraph, "#") || strings.HasPrefix(paragraph, "<") {
				continue
			}
			preview := digestParagraph(paragraph)
			if preview == "" || slices.Contains(lead, preview) {
				continue
			}
			b.WriteString("- " + preview + "\n\n")
			count++
			if count == 3 {
				break
			}
		}
		b.WriteString("\n\n[World roundup](" + origin.Self() + "/blog/post?id=" + url.QueryEscape(roundup.ID) + ")\n\n")
	}
	if len(reading) > 0 {
		b.WriteString("## Further reading\n\n")
	}
	for _, p := range reading {
		b.WriteString("- **[" + briefText(p.Title) + "](" + origin.Self() + "/blog/post?id=" + url.QueryEscape(p.ID) + ")**")
		if preview := digestParagraph(p.Content); preview != "" && !slices.Contains(lead, preview) {
			b.WriteString(" — " + preview)
		}
		b.WriteString("\n\n")
	}
	if roundup == nil && len(reading) == 0 {
		subject := "blog digests"
		if topic != "" {
			subject = topic + " digests"
		}
		b.WriteString("No new " + subject + " were published today.\n\n[Browse the blog](" + origin.Self() + "/blog)\n\n")
	}
	b.WriteString("[Manage Evening Digest](" + origin.Self() + "/work?view=scheduled&event=research)")
	return b.String(), nil
}

func digestParagraph(content string) string {
	for _, paragraph := range strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n\n") {
		paragraph = strings.TrimSpace(paragraph)
		if paragraph == "" || strings.HasPrefix(paragraph, "#") || strings.HasPrefix(paragraph, "<") {
			continue
		}
		// Render first, then shorten visible text: never slice through link syntax.
		tokenizer := html.NewTokenizer(strings.NewReader(app.RenderString(paragraph)))
		var plain strings.Builder
		for {
			kind := tokenizer.Next()
			if kind == html.ErrorToken {
				break
			}
			if kind == html.TextToken {
				plain.Write(tokenizer.Text())
			}
		}
		paragraph = strings.TrimSpace(plain.String())
		words := strings.Fields(paragraph)
		if len(words) > 35 {
			// Keep only complete sentences inside the preview budget. A linked
			// title is preferable to a fragment when the opening sentence is too long.
			runes := []rune(strings.Join(words[:35], " "))
			end := 0
			for i, r := range runes {
				if (r == '.' || r == '!' || r == '?') && (i+1 == len(runes) || unicode.IsSpace(runes[i+1])) {
					end = i + 1
				}
			}
			if end == 0 {
				return ""
			}
			paragraph = string(runes[:end])
		}
		// This excerpt is embedded in Markdown; keep visible punctuation literal.
		return strings.NewReplacer("\\", "\\\\", "[", "\\[", "]", "\\]", "*", "\\*", "_", "\\_", "`", "\\`", "<", "&lt;", ">", "&gt;").Replace(paragraph)
	}
	return ""
}
