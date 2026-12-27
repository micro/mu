package code

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"mu/internal/service"
	"net/http"
	"strings"
	"testing"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestReadOnlyCode(t *testing.T) {
	ctx := service.WithAccount(context.Background(), "reader")
	old := githubClient
	defer func() { githubClient = old; pages = map[string]cachedPage{} }()
	seen := map[string]int{}
	githubClient = &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		if r.Method != "GET" || r.Header.Get("Authorization") != "" {
			t.Error("expected anonymous read")
		}
		key := r.URL.Host + r.URL.Path
		seen[key]++
		var data string
		switch key {
		case "github.com/trending/go", "github.com/trending":
			if r.URL.Query().Get("since") != "daily" {
				t.Error("not daily")
			}
			data = `<article class="Box-row"><h2><a href="/micro/mu">Mu</a></h2><p>Hello</p><span itemprop="programmingLanguage">Go</span><a href="/micro/mu/stargazers">1,234</a></article>`
		case "api.github.com/search/repositories":
			if r.URL.Query().Get("q") != "mu & tools" {
				t.Error(r.URL)
			}
			data = `{"items":[{"full_name":"micro/mu","description":"<script>bad</script>","stargazers_count":7}]}`
		case "api.github.com/repos/micro/mu/readme":
			data = `{"type":"file","path":"README.md","encoding":"base64","content":"IyBNdQ=="}`
		case "api.github.com/repos/micro/mu/contents":
			data = `[{"name":"a #.go","type":"file"},{"name":"pkg","type":"dir"}]`
		case "api.github.com/repos/micro/mu/contents/a #.go":
			data = fmt.Sprintf(`{"type":"file","path":"a #.go","encoding":"base64","content":"%s"}`, base64.StdEncoding.EncodeToString([]byte("<script>demo</script>")))
		default:
			t.Errorf("unexpected request %s", r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(data))}, nil
	})}
	for _, lang := range []string{"", "go", "all"} {
		var out SearchResponse
		if err := (Server{}).Search(ctx, &SearchRequest{Language: lang}, &out); err != nil || len(out.Repositories) != 1 || out.Repositories[0].Stars != 1234 {
			t.Fatal(err, out)
		}
	}
	if seen["github.com/trending/go"] != 1 || seen["github.com/trending"] != 1 {
		t.Fatal(seen)
	}
	if s := browse(ctx, "token", "", "mu & tools"); !strings.Contains(s, "micro/mu") || strings.Contains(s, "<script>") {
		t.Fatal(s)
	}
	for file, want := range map[string]string{"": "Mu", ".": "a+%23.go", "a #.go": "&lt;script&gt;demo"} {
		if s := repository(ctx, "micro/mu", file); !strings.Contains(s, want) || strings.Contains(s, "<script>") {
			t.Fatal(s)
		}
	}
	for _, p := range []string{"../other", "/etc", "a/../b", "a\\b"} {
		if (Server{}).Read(ctx, &ReadRequest{"micro/mu", p}, &ReadResponse{}) == nil {
			t.Fatal(p)
		}
	}
	if (Server{}).Search(context.Background(), &SearchRequest{}, &SearchResponse{}) == nil || (Server{}).Read(context.Background(), &ReadRequest{"micro/mu", "."}, &ReadResponse{}) == nil {
		t.Fatal("missing account")
	}
}
