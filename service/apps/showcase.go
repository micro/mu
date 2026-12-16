package apps

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"mu/internal/auth"
	"mu/internal/data"
	"mu/internal/flag"
	"mu/internal/service"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

type ShowcaseRequest struct{}
type ShowcaseSubmission struct {
	Slug string `json:"slug"`
}
type ShowcaseVote struct {
	Slug   string `json:"slug"`
	Remove bool   `json:"remove"`
}
type ShowcaseItem struct {
	Slug        string `json:"slug"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Author      string `json:"author"`
	Votes       int    `json:"votes"`
	Submitted   int64  `json:"submitted"`
}
type ShowcaseResponse struct {
	Week  string         `json:"week"`
	Items []ShowcaseItem `json:"items"`
}

type showcaseRecord struct {
	Link, Submitter string
	AppID           string
	Submitted       int64
	Voters          map[string]bool
}
type showcaseBoard struct {
	Seeded  bool
	Week    string
	Entries map[string]*showcaseRecord
}

var showcaseMu sync.Mutex

const showcaseDailyLimit = 3

// Older boards keyed the only entry by the weekly owner hash. Keep reading
// those records in place, including their existing votes and timestamps.
func (b *showcaseBoard) add(owner, key string, entry *showcaseRecord, now time.Time) error {
	start := now.UTC().Truncate(24 * time.Hour).Unix()
	count := 0
	for k, record := range b.Entries {
		if (k == owner || strings.HasPrefix(k, owner+"/")) && record.Submitted >= start {
			count++
		}
	}
	if count >= showcaseDailyLimit {
		return fmt.Errorf("You’ve submitted %d apps today. You can submit again at midnight UTC.", showcaseDailyLimit)
	}
	entry.Submitted = now.Unix()
	entry.Voters = map[string]bool{}
	b.Entries[owner+"/"+key] = entry
	return nil
}

func showcaseWeek(now time.Time) string {
	y, w := now.UTC().ISOWeek()
	return fmt.Sprintf("%04d-W%02d", y, w)
}

func (Server) Showcase(ctx context.Context, req *ShowcaseRequest, rsp *ShowcaseResponse) error {
	return runShowcase(ctx, "", "", false, rsp)
}
func (Server) Submit(ctx context.Context, req *ShowcaseSubmission, rsp *ShowcaseResponse) error {
	return runShowcase(ctx, "submit", req.Slug, false, rsp)
}
func (Server) Upvote(ctx context.Context, req *ShowcaseVote, rsp *ShowcaseResponse) error {
	return runShowcase(ctx, "vote", req.Slug, req.Remove, rsp)
}

func eligibleForShowcase(a *App) bool {
	return a != nil && a.Public && !a.Unlisted && !a.paid() && a.ID != "" && !a.Official && !isManagedXYZ(a)
}

// Launch entries are tied to the installed app ID, never just a matching URL.
var launchApps = map[string]bool{
	"binary-stars": true, "colour-club": true, "kanban": true, "meal-planner": true,
	"pattern-play": true, "pendulum-lab": true, "ping-pong": true, "saturn-rings": true,
	"whiteboard": true, "world-explorer": true,
}

func launchApp(a *App) bool {
	return a != nil && a.AuthorID == auth.OperatorID && isManagedXYZ(a) && launchApps[a.Installation.Slug] &&
		a.Public && !a.Unlisted && !a.Official && !a.paid() && a.ID != ""
}

func visibleOnBoard(a *App) bool {
	return (eligibleForShowcase(a) || launchApp(a)) && !auth.IsBanned(a.AuthorID) && !flag.IsHidden("app", a.Slug)
}

// Keep one current board. Only return live public metadata, never voter IDs.
// A replacement at the same URL must not inherit an earlier entry's votes.
func runShowcase(ctx context.Context, action, slug string, remove bool, rsp *ShowcaseResponse) error {
	const key = "apps-showcase.json"
	showcaseMu.Lock()
	defer showcaseMu.Unlock()
	now := time.Now().UTC()
	week := showcaseWeek(now)
	var board showcaseBoard
	if err := data.LoadJSON(key, &board); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if board.Week != week || board.Entries == nil {
		board = showcaseBoard{Seeded: board.Seeded, Week: week, Entries: map[string]*showcaseRecord{}}
	}
	caller := service.AccountFrom(ctx)
	identity := func(id string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(week+"/"+id))) }
	mutex.RLock()
	defer mutex.RUnlock()
	keyFor := func(a *App) string {
		if launchApp(a) {
			return "launch/" + a.ID
		}
		owner := identity(a.AuthorID)
		if legacy := board.Entries[owner]; legacy != nil && legacy.AppID == a.ID {
			return owner
		}
		return owner + "/app/" + a.ID
	}
	if action == "seed" {
		if board.Seeded {
			return nil
		}
		for _, a := range apps {
			if launchApp(a) && visibleOnBoard(a) {
				board.Entries[keyFor(a)] = &showcaseRecord{AppID: a.ID, Submitted: now.Unix(), Voters: map[string]bool{}}
				board.Seeded = true
			}
		}
		if board.Seeded {
			return data.SaveJSON(key, board)
		}
		return nil
	}
	if action != "" {
		if caller == "" {
			return errors.New("sign in to submit or vote")
		}
		slug = strings.TrimSpace(slug)
		if strings.Contains(slug, ":") {
			if e := externalAction(&board, caller, identity(caller), action, slug, remove, now); e != nil {
				return e
			}
		} else {
			a := apps[slug]
			if a == nil {
				a = aliasTarget(slug)
			}
			if !visibleOnBoard(a) || (action == "submit" && launchApp(a)) {
				return errors.New("choose a free public app you published on Micro")
			}
			owner := keyFor(a)
			entry := board.Entries[owner]
			if action == "submit" {
				if caller != a.AuthorID {
					return errors.New("only the creator can submit this app")
				}
				if entry != nil {
					return errors.New("This app is already in this week’s Showcase.")
				}
				if err := board.add(identity(caller), "app/"+a.ID, &showcaseRecord{AppID: a.ID}, now); err != nil {
					return err
				}
			} else {
				if caller == a.AuthorID {
					return errors.New("you cannot vote for your own app")
				}
				if entry == nil || entry.AppID != a.ID {
					return errors.New("this app is not in the current showcase")
				}
				if remove {
					delete(entry.Voters, identity(caller))
				} else {
					entry.Voters[identity(caller)] = true
				}
			}
		}
		if err := data.SaveJSON(key, board); err != nil {
			return err
		}
	}
	rsp.Week = week
	rsp.Items = []ShowcaseItem{}
	for _, e := range board.Entries {
		if e.Link == "" || auth.IsBanned(e.Submitter) || flag.IsHidden("app", e.Link) {
			continue
		}
		link, host, title, err := showcaseLink(e.Link)
		if err == nil {
			rsp.Items = append(rsp.Items, ShowcaseItem{Slug: link, Name: title, Description: host, Votes: len(e.Voters), Submitted: e.Submitted})
		}
	}
	for _, a := range apps {
		e := board.Entries[keyFor(a)]
		if e == nil || e.AppID != a.ID || !visibleOnBoard(a) {
			continue
		}
		rsp.Items = append(rsp.Items, ShowcaseItem{shareSlugLocked(a.Slug), a.Name, a.Description, a.Author, len(e.Voters), e.Submitted})
	}
	sort.Slice(rsp.Items, func(i, j int) bool {
		a, b := rsp.Items[i], rsp.Items[j]
		if a.Votes != b.Votes {
			return a.Votes > b.Votes
		}
		if a.Submitted != b.Submitted {
			return a.Submitted > b.Submitted
		}
		return a.Slug < b.Slug
	})
	return nil
}

// StudioPreview uses the weekly rankings, falling back to catalogue examples
// between rounds. Public links can differ from the slug serving the icon.
type StudioTile struct {
	Name, Slug, IconSlug string
}

func StudioPreview(ctx context.Context) (string, []StudioTile) {
	var board ShowcaseResponse
	if err := (Server{}).Showcase(ctx, &ShowcaseRequest{}, &board); err != nil {
		board.Items = nil
	}
	var showcase string
	var tiles []StudioTile
	icons := make(map[string]string)
	for _, a := range Public() {
		if a.Unlisted || a.paid() {
			continue
		}
		if isManagedXYZ(a) && a.Installation.Slug == "showcase" {
			showcase = a.Slug
		}
		if len(board.Items) == 0 && launchApp(a) {
			tiles = append(tiles, StudioTile{a.Name, a.Slug, a.Slug})
		}
		icons[a.Slug] = a.Slug
		if a.PublicSlug != "" {
			icons[a.PublicSlug] = a.Slug
		}
	}
	for _, item := range board.Items {
		if icon := icons[item.Slug]; icon != "" {
			tiles = append(tiles, StudioTile{item.Name, item.Slug, icon})
		}
	}
	return showcase, tiles[:min(len(tiles), 5)]
}
