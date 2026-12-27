package code

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strconv"

	"mu/internal/service"
)

type IssuesRequest struct {
	Repository    string `json:"repository" required:"true" description:"Public owner/repository, for example micro/mu"`
	Kind          string `json:"kind" description:"issue (default) or pr"`
	State         string `json:"state" description:"open (default), closed or all"`
	ExcludeAuthor string `json:"exclude_author" description:"Optional GitHub login to omit"`
	Page          int    `json:"page" description:"Page from 1 to 40, 25 results per page"`
}
type Issue struct {
	Number  int    `json:"number"`
	Title   string `json:"title"`
	Author  string `json:"author"`
	State   string `json:"state"`
	URL     string `json:"url"`
	Updated string `json:"updated"`
}
type IssuesResponse struct {
	Items      []Issue `json:"items"`
	Total      int     `json:"total"`
	Incomplete bool    `json:"incomplete"`
}

var login = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9-]{0,38}$`)

func (Server) Issues(ctx context.Context, q *IssuesRequest, r *IssuesResponse) error {
	if service.AccountFrom(ctx) == "" {
		return service.Fail(401, "sign in to search GitHub")
	}
	if !validRepo(q.Repository) {
		return service.Fail(400, "expected owner/repository")
	}
	kind, state, page := q.Kind, q.State, q.Page
	if kind == "" {
		kind = "issue"
	}
	if state == "" {
		state = "open"
	}
	if page == 0 {
		page = 1
	}
	if (kind != "issue" && kind != "pr") || (state != "open" && state != "closed" && state != "all") || page < 1 || page > 40 {
		return service.Fail(400, "invalid kind, state or page")
	}
	query := "repo:" + q.Repository + " is:" + kind
	if state != "all" {
		query += " is:" + state
	}
	if q.ExcludeAuthor != "" {
		if !login.MatchString(q.ExcludeAuthor) {
			return service.Fail(400, "expected a GitHub login")
		}
		query += " -author:" + q.ExcludeAuthor
	}
	v := url.Values{"q": {query}, "sort": {"updated"}, "order": {"desc"}, "per_page": {"25"}, "page": {strconv.Itoa(page)}}
	b, err := fetch(ctx, "https://api.github.com/search/issues?"+v.Encode())
	if err != nil {
		return err
	}
	var result struct {
		Total      int  `json:"total_count"`
		Incomplete bool `json:"incomplete_results"`
		Items      []struct {
			Number       int
			Title, State string
			Updated      string `json:"updated_at"`
			URL          string `json:"html_url"`
			User         struct{ Login string }
		}
	}
	if err := json.Unmarshal(b, &result); err != nil {
		return fmt.Errorf("invalid GitHub search response: %w", err)
	}
	r.Total, r.Incomplete = result.Total, result.Incomplete
	r.Items = make([]Issue, 0, len(result.Items))
	for _, i := range result.Items {
		r.Items = append(r.Items, Issue{Number: i.Number, Title: i.Title, State: i.State, Author: i.User.Login, URL: i.URL, Updated: i.Updated})
	}
	return nil
}
