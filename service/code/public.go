package code

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/PuerkitoBio/goquery"
	"golang.org/x/sync/singleflight"
	"mu/internal/service"
)

type SearchRequest struct {
	Query    string `json:"query" description:"GitHub repository search. Leave empty for daily trending repositories."`
	Language string `json:"language" description:"go or all. Defaults to Go for trending and all for search."`
}
type Repository struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Language    string `json:"language"`
	Stars       int    `json:"stars"`
}
type SearchResponse struct {
	Repositories []Repository `json:"repositories"`
}
type ReadRequest struct {
	Repository string `json:"repository" required:"true" description:"Public GitHub owner/repository"`
	Path       string `json:"path" description:"Omit for README, use . for the root directory or a relative file or directory path"`
}
type Entry struct {
	Name string `json:"name"`
	Type string `json:"type"`
}
type ReadResponse struct {
	Entries   []Entry `json:"entries,omitempty"`
	Text      string  `json:"text,omitempty"`
	File      string  `json:"file,omitempty"`
	Truncated bool    `json:"truncated,omitempty"`
}

var repoName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}/[A-Za-z0-9_.-]{1,100}$`)

func validRepo(s string) bool { return repoName.MatchString(s) && path.Clean(s) == s }

var githubClient = &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

type cachedPage struct {
	data  []byte
	until time.Time
}

var pages = map[string]cachedPage{}
var pagesMu sync.Mutex
var fetching singleflight.Group

// Only fixed public, credential-free resources are shared. Never retain search terms.
func publicGet(ctx context.Context, address string, ttl time.Duration) ([]byte, error) {
	if ttl == 0 {
		return fetch(ctx, address)
	}
	pagesMu.Lock()
	p := pages[address]
	pagesMu.Unlock()
	if time.Now().Before(p.until) {
		return p.data, nil
	}
	result := fetching.DoChan(address, func() (any, error) {
		b, err := fetch(context.Background(), address)
		if err == nil {
			pagesMu.Lock()
			if len(pages) >= 48 {
				for k := range pages {
					delete(pages, k)
					break
				}
			}
			pages[address] = cachedPage{b, time.Now().Add(ttl)}
			pagesMu.Unlock()
		}
		return b, err
	})
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case r := <-result:
		if r.Err != nil {
			return nil, r.Err
		}
		return r.Val.([]byte), nil
	}
}
func fetch(ctx context.Context, address string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, fmt.Errorf("invalid GitHub request")
	}
	req.Header.Set("User-Agent", "Mu-Code")
	resp, err := githubClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("GitHub is unavailable. Try again later.")
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 200:
	case 403, 429:
		return nil, fmt.Errorf("GitHub limited access. Try again later.")
	case 404:
		return nil, fmt.Errorf("No public repository, README or file found at this location.")
	default:
		return nil, fmt.Errorf("GitHub returned HTTP %d", resp.StatusCode)
	}
	const limit = 2 << 20
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(b) > limit {
		return nil, fmt.Errorf("cannot preview this GitHub response")
	}
	return b, nil
}

func (Server) Search(ctx context.Context, q *SearchRequest, out *SearchResponse) error {
	if service.AccountFrom(ctx) == "" {
		return service.Fail(401, "sign in to browse code")
	}
	query := strings.TrimSpace(q.Query)
	lang := strings.ToLower(q.Language)
	if len(query) > 256 || (lang != "" && lang != "go" && lang != "all") {
		return service.Fail(400, "use a shorter query and select Go or all languages")
	}
	if query == "" {
		suffix := "/go"
		if lang == "all" {
			suffix = ""
		}
		b, err := publicGet(ctx, "https://github.com/trending"+suffix+"?since=daily", 15*time.Minute)
		if err != nil {
			return err
		}
		out.Repositories, err = trending(b)
		return err
	}
	if lang == "go" {
		query += " language:go"
	}
	b, err := publicGet(ctx, "https://api.github.com/search/repositories?per_page=20&q="+url.QueryEscape(query), 0)
	if err != nil {
		return err
	}
	var v struct {
		Items []struct {
			Name                  string `json:"full_name"`
			Stars                 int    `json:"stargazers_count"`
			Description, Language string
		}
	}
	if json.Unmarshal(b, &v) != nil || v.Items == nil {
		return fmt.Errorf("could not read GitHub search results")
	}
	for _, r := range v.Items {
		if validRepo(r.Name) {
			out.Repositories = append(out.Repositories, Repository{r.Name, r.Description, r.Language, r.Stars})
		}
	}
	return nil
}
func trending(b []byte) ([]Repository, error) {
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	var items []Repository
	doc.Find("article.Box-row").Each(func(_ int, row *goquery.Selection) {
		name := strings.TrimPrefix(row.Find("h2 a").AttrOr("href", ""), "/")
		if !validRepo(name) {
			return
		}
		clean := func(selector string) string {
			return strings.Join(strings.Fields(row.Find(selector).First().Text()), " ")
		}
		stars, _ := strconv.Atoi(strings.ReplaceAll(clean(`a[href$="/stargazers"]`), ",", ""))
		items = append(items, Repository{name, clean("p"), clean("[itemprop=programmingLanguage]"), stars})
	})
	if len(items) == 0 {
		return nil, fmt.Errorf("Trending repositories are unavailable. Try searching GitHub.")
	}
	return items, nil
}

func (Server) Read(ctx context.Context, q *ReadRequest, out *ReadResponse) error {
	if service.AccountFrom(ctx) == "" {
		return service.Fail(401, "sign in to read code")
	}
	if !validRepo(q.Repository) {
		return service.Fail(400, "use GitHub owner/repository")
	}
	endpoint := "https://api.github.com/repos/" + q.Repository
	switch q.Path {
	case "":
		endpoint += "/readme"
	case ".":
		endpoint += "/contents"
	default:
		if len(q.Path) > 1024 || strings.ContainsAny(q.Path, "\\\x00") || path.Clean(q.Path) != q.Path || path.IsAbs(q.Path) || q.Path == ".." || strings.HasPrefix(q.Path, "../") {
			return service.Fail(400, "use a repository-relative path")
		}
		endpoint += "/contents/" + (&url.URL{Path: q.Path}).EscapedPath()
	}
	b, err := publicGet(ctx, endpoint, 3*time.Minute)
	if err != nil {
		return err
	}
	b = bytes.TrimSpace(b)
	if len(b) > 0 && b[0] == '[' {
		if json.Unmarshal(b, &out.Entries) != nil {
			return fmt.Errorf("invalid directory listing")
		}
		out.Truncated = len(out.Entries) >= 1000
		return nil
	}
	var f struct{ Type, Encoding, Content, Path string }
	if json.Unmarshal(b, &f) != nil || f.Type != "file" || f.Encoding != "base64" {
		return fmt.Errorf("only text files up to 1 MB can be previewed")
	}
	raw, err := base64.StdEncoding.DecodeString(f.Content)
	if err != nil || !utf8.Valid(raw) || bytes.IndexByte(raw, 0) >= 0 {
		return fmt.Errorf("this file is not readable text")
	}
	if len(raw) > 65536 {
		raw = raw[:65536]
		for !utf8.Valid(raw) {
			raw = raw[:len(raw)-1]
		}
		out.Truncated = true
	}
	out.File = f.Path
	out.Text = string(raw)
	return nil
}
