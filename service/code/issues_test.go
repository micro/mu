package code

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"mu/internal/service"
)

func TestContributorSearch(t *testing.T) {
	ctx := service.WithAccount(context.Background(), "owner")
	old := githubClient
	defer func() { githubClient = old }()
	githubClient = &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "api.github.com" || r.URL.Path != "/search/issues" || r.URL.Query().Get("q") != "repo:micro/mu is:issue is:open -author:asim" || r.Header.Get("Authorization") != "" {
			t.Fatal("unexpected GitHub request")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"total_count":1,"items":[{"number":42,"user":{"login":"contributor"},"title":"Example","html_url":"https://github.com/micro/mu/issues/42"}]}`))}, nil
	})}
	var got IssuesResponse
	q := IssuesRequest{Repository: "micro/mu", ExcludeAuthor: "asim"}
	if err := (Server{}).Issues(ctx, &q, &got); err != nil || got.Total != 1 || len(got.Items) != 1 || got.Items[0].Author != "contributor" || got.Items[0].Number != 42 {
		t.Fatal(got, err)
	}
	if (Server{}).Issues(context.Background(), &q, &got) == nil {
		t.Fatal("anonymous access")
	}
	for _, bad := range []IssuesRequest{{Repository: "micro/mu is:closed"}, {Repository: "micro/mu", ExcludeAuthor: "user is:pr"}, {Repository: "micro/mu", Kind: "unknown"}, {Repository: "micro/mu", Page: 41}} {
		if (Server{}).Issues(ctx, &bad, &got) == nil {
			t.Fatal(bad)
		}
	}
}

func TestPullRequestSearchFailure(t *testing.T) {
	old := githubClient
	defer func() { githubClient = old }()
	githubClient = &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Query().Get("q") != "repo:micro/mu is:pr" {
			t.Fatal(r.URL)
		}
		return &http.Response{StatusCode: 403, Body: http.NoBody}, nil
	})}
	if err := (Server{}).Issues(service.WithAccount(context.Background(), "owner"), &IssuesRequest{Repository: "micro/mu", Kind: "pr", State: "all"}, &IssuesResponse{}); err == nil {
		t.Fatal("failed lookup shown as empty")
	}
}
