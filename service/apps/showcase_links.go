package apps

import (
	"errors"
	"mu/internal/auth"
	"mu/internal/flag"
	"mu/internal/origin"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Use the public HTTPS link as the entry key on the wire, so existing
// Submit and Upvote clients need no additional permissions or RPCs.
// The server never downloads the submitted content.
var siteName = regexp.MustCompile(`^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)

func showcaseLink(raw string) (string, string, string, error) {
	u, e := url.Parse(raw)
	self, _ := url.Parse(origin.Self())
	if e != nil || len(raw) > 512 || u.Scheme != "https" || u.User != nil || u.Port() != "" && u.Port() != "443" || strings.Contains(raw, "\\") {
		return "", "", "", errors.New("use a public HTTPS link without credentials or a custom port")
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if !siteName.MatchString(host) || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".internal") || host == "micro.mu" || self != nil && strings.EqualFold(host, self.Hostname()) {
		return "", "", "", errors.New("use a public external website or a Micro app slug")
	}
	u.Host = host
	if u.Path == "" {
		u.Path = "/"
	}
	title := strings.Trim(u.Path, "/")
	if i := strings.LastIndex(title, "/"); i >= 0 {
		title = title[i+1:]
	}
	title = strings.TrimSpace(strings.NewReplacer("-", " ", "_", " ").Replace(title))
	if title == "" || len(title) > 80 {
		title = host
	} else {
		r, n := utf8.DecodeRuneInString(title)
		title = string(unicode.ToUpper(r)) + title[n:]
	}
	return u.String(), host, title, nil
}

// Compare URLs without changing the actual link that opens for visitors.
func showcaseLinkKey(link string) string {
	u, err := url.Parse(link)
	if err != nil {
		return link
	}
	u.Fragment = ""
	u.Path = strings.TrimRight(u.Path, "/")
	q := u.Query()
	for k := range q {
		if strings.HasPrefix(strings.ToLower(k), "utm_") || k == "gclid" || k == "fbclid" {
			q.Del(k)
		}
	}
	u.RawQuery = q.Encode()
	u.ForceQuery = false
	return u.String()
}

func externalAction(board *showcaseBoard, caller, who, action, raw string, remove bool, now time.Time) error {
	link, _, _, e := showcaseLink(raw)
	if e != nil {
		return e
	}
	if auth.IsBanned(caller) || flag.IsHidden("app", link) {
		return errors.New("entry unavailable")
	}
	key := showcaseLinkKey(link)
	for _, entry := range board.Entries {
		if entry.Link == "" || showcaseLinkKey(entry.Link) != key {
			continue
		}
		if action == "submit" {
			return errors.New("This link is already in this week’s Showcase.")
		}
		if entry.Submitter == caller {
			return errors.New("you cannot vote for your own submission")
		}
		if remove {
			delete(entry.Voters, who)
		} else {
			entry.Voters[who] = true
		}
		return nil
	}
	if action != "submit" {
		return errors.New("link is not in this week’s showcase")
	}
	return board.add(who, "link/"+key, &showcaseRecord{Link: link, Submitter: caller}, now)
}
