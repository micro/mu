package apps

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"mu/internal/data"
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
	AppID     string
	Submitted int64
	Voters    map[string]bool
}
type showcaseBoard struct {
	Week    string
	Entries map[string]*showcaseRecord
}

var showcaseMu sync.Mutex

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
	return a != nil && a.Public && !a.Unlisted && a.Price == 0 && a.ID != "" && !a.Official && !isManagedXYZ(a)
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
		board = showcaseBoard{week, map[string]*showcaseRecord{}}
	}
	caller := service.AccountFrom(ctx)
	identity := func(id string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(week+"/"+id))) }
	mutex.RLock()
	defer mutex.RUnlock()
	if action != "" {
		if caller == "" {
			return errors.New("sign in to submit or vote")
		}
		slug = strings.TrimSpace(slug)
		a := apps[slug]
		if a == nil {
			a = aliasTarget(slug)
		}
		if !eligibleForShowcase(a) {
			return errors.New("choose a free public app you published on Micro")
		}
		owner := identity(a.AuthorID)
		entry := board.Entries[owner]
		if action == "submit" {
			if caller != a.AuthorID {
				return errors.New("only the creator can submit this app")
			}
			if entry != nil && entry.AppID != a.ID {
				return errors.New("you have already submitted an app this week")
			}
			if entry == nil {
				board.Entries[owner] = &showcaseRecord{a.ID, now.Unix(), map[string]bool{}}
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
		if err := data.SaveJSON(key, board); err != nil {
			return err
		}
	}
	rsp.Week = week
	rsp.Items = []ShowcaseItem{}
	for _, a := range apps {
		if !eligibleForShowcase(a) {
			continue
		}
		e := board.Entries[identity(a.AuthorID)]
		if e == nil || e.AppID != a.ID {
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
