package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

// Scan public employer boards once for the instance. No user search or CV
// leaves the instance. A self-hosted installation starts on first use.
type jobBoard struct{ name, provider, slug string }

var boards = []jobBoard{
	{"Monzo", "greenhouse", "monzo"}, {"Grafana Labs", "greenhouse", "grafanalabs"},
	{"Cloudflare", "greenhouse", "cloudflare"}, {"Canonical", "greenhouse", "canonical"},
	{"Anthropic", "greenhouse", "anthropic"}, {"Elastic", "greenhouse", "elastic"},
	{"OpenAI", "ashby", "openai"}, {"Vercel", "ashby", "vercel"}, {"Linear", "ashby", "linear"},
	{"Supabase", "ashby", "supabase"}, {"Lovable", "ashby", "lovable"}, {"ElevenLabs", "ashby", "elevenlabs"},
	{"Volta", "ashby", "volta"}, {"Neuphonic", "ashby", "neuphonic"}, {"Cogna", "ashby", "cogna"},
}

type Job struct {
	Company  string `json:"company"`
	Title    string `json:"title"`
	Location string `json:"location"`
	URL      string `json:"url"`
	Updated  string `json:"updated"`
}
type JobsRequest struct {
	Role     string `json:"role" description:"Comma-separated alternatives in the job title"`
	Location string `json:"location" description:"Comma-separated locations"`
	Offset   int    `json:"offset"`
	Limit    int    `json:"limit"`
}
type JobsResponse struct {
	Items   []Job  `json:"items"`
	Total   int    `json:"total"`
	Boards  int    `json:"boards"`
	Checked string `json:"checked"`
}
type jobSnapshot struct {
	roles   []Job
	checked time.Time
	count   int
}

var jobFeed struct {
	sync.RWMutex
	once    sync.Once
	current jobSnapshot
	first   chan struct{}
}

func (b jobBoard) load(ctx context.Context) ([]Job, error) {
	endpoint := "https://boards-api.greenhouse.io/v1/boards/" + b.slug + "/jobs"
	if b.provider == "ashby" {
		endpoint = "https://api.ashbyhq.com/posting-api/job-board/" + b.slug
	}
	req, err := http.NewRequestWithContext(ctx, "GET", endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Micro/1.0 public job directory")
	res, err := fetchClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("board status %d", res.StatusCode)
	}
	return b.decode(io.LimitReader(res.Body, 24<<20))
}

func (b jobBoard) decode(r io.Reader) ([]Job, error) {
	var data struct {
		Jobs []struct {
			Title     string
			Location  json.RawMessage
			Secondary []struct{ Location string } `json:"secondaryLocations"`
			Listed    bool                        `json:"isListed"`
			Remote    bool                        `json:"isRemote"`
			JobURL    string                      `json:"jobUrl"`
			Published string                      `json:"publishedAt"`
			URL       string                      `json:"absolute_url"`
			Updated   string                      `json:"updated_at"`
		}
	}
	if err := json.NewDecoder(r).Decode(&data); err != nil || data.Jobs == nil {
		return nil, errors.New("invalid board")
	}
	var out []Job
	for _, x := range data.Jobs {
		var place string
		if b.provider == "ashby" {
			if !x.Listed {
				continue
			}
			json.Unmarshal(x.Location, &place)
			for _, other := range x.Secondary {
				if other.Location != "" {
					place += " · " + other.Location
				}
			}
			if x.Remote && !strings.Contains(strings.ToLower(place), "remote") {
				place += " · Remote"
			}
			x.URL, x.Updated = x.JobURL, x.Published
		} else {
			var l struct{ Name string }
			json.Unmarshal(x.Location, &l)
			place = l.Name
		}
		u, err := url.Parse(x.URL)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || strings.TrimSpace(x.Title) == "" || len(x.Title) > 250 || len(place) > 800 || len(x.URL) > 1800 {
			continue
		}
		stamp, _ := time.Parse(time.RFC3339, x.Updated)
		out = append(out, Job{b.name, x.Title, place, x.URL, stamp.UTC().Format(time.RFC3339)})
	}
	return out, nil
}

func scanJobs() {
	type result struct {
		jobs []Job
		err  error
	}
	ch := make(chan result, len(boards))
	sem := make(chan struct{}, 4)
	for _, b := range boards {
		go func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			rows, err := b.load(context.Background())
			ch <- result{rows, err}
		}()
	}
	next := jobSnapshot{}
	seen := map[string]bool{}
	for range boards {
		r := <-ch
		if r.err != nil {
			continue
		}
		next.count++
		for _, x := range r.jobs {
			if !seen[x.URL] {
				seen[x.URL] = true
				next.roles = append(next.roles, x)
			}
		}
	}
	if next.count == 0 {
		return
	}
	sort.Slice(next.roles, func(i, j int) bool {
		a, b := next.roles[i], next.roles[j]
		if a.Updated == b.Updated {
			return a.URL < b.URL
		}
		return a.Updated > b.Updated
	})
	next.checked = time.Now().UTC()
	jobFeed.Lock()
	jobFeed.current = next
	jobFeed.Unlock()
}
func matchesTerms(value, query string) bool {
	value = strings.ToLower(value)
	for _, term := range strings.Split(strings.ToLower(query), ",") {
		if t := strings.TrimSpace(term); t != "" && strings.Contains(value, t) {
			return true
		}
	}
	return strings.Trim(query, " ,") == ""
}
func (s jobSnapshot) search(req *JobsRequest) JobsResponse {
	rsp := JobsResponse{Items: []Job{}, Boards: s.count, Checked: s.checked.Format(time.RFC3339)}
	limit := req.Limit
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	for _, j := range s.roles {
		if !matchesTerms(j.Title, req.Role) || !matchesTerms(j.Location, req.Location) {
			continue
		}
		if rsp.Total >= req.Offset && len(rsp.Items) < limit {
			rsp.Items = append(rsp.Items, j)
		}
		rsp.Total++
	}
	return rsp
}
func (Server) Jobs(ctx context.Context, req *JobsRequest, rsp *JobsResponse) error {
	if len(req.Role) > 200 || len(req.Location) > 200 || req.Offset < 0 {
		return errors.New("invalid job filters")
	}
	jobFeed.once.Do(func() {
		jobFeed.first = make(chan struct{})
		go func() {
			scanJobs()
			close(jobFeed.first)
			for {
				jobFeed.RLock()
				ok := jobFeed.current.count > 0
				jobFeed.RUnlock()
				delay := 6 * time.Hour
				if !ok {
					delay = 10 * time.Minute
				}
				time.Sleep(delay)
				scanJobs()
			}
		}()
	})
	select {
	case <-jobFeed.first:
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(3 * time.Second):
		return errors.New("employer boards are refreshing, retry shortly")
	}
	jobFeed.RLock()
	s := jobFeed.current
	jobFeed.RUnlock()
	if s.count == 0 || time.Since(s.checked) > 24*time.Hour {
		return errors.New("employer boards unavailable")
	}
	*rsp = s.search(req)
	return nil
}

// CachedJobSummary describes the public feed without initiating a network request.
func CachedJobSummary() string {
	jobFeed.RLock()
	s := jobFeed.current
	jobFeed.RUnlock()
	if s.count == 0 || time.Since(s.checked) > 24*time.Hour {
		return "Live board totals are not available. Use web_jobs to check current listings."
	}
	return fmt.Sprintf("Public job index as of %s: %d listings across %d employer boards before filters. Viewer filters and shortlist are unknown. Use web_jobs to check roles and locations.", s.checked.Format(time.RFC3339), len(s.roles), s.count)
}

// JobIndexStatus reads the last successful scan without starting a scan.
func JobIndexStatus() string {
	jobFeed.RLock()
	s := jobFeed.current
	jobFeed.RUnlock()
	if s.count == 0 {
		return "No completed scan on this server. Opening a job search requests the first scan."
	}
	state := "Last successful scan"
	if time.Since(s.checked) > 24*time.Hour {
		state = "Outdated results withheld. Last successful scan"
	}
	return fmt.Sprintf("%s: %s · %d of %d boards · %d listings before filters", state, s.checked.UTC().Format("2 Jan 2006 15:04 UTC"), s.count, len(boards), len(s.roles))
}
