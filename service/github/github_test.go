package github

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"mu/internal/service"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestContributorSearch(t *testing.T) {
	ctx := service.WithAccount(context.Background(), "owner")
	c := &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "api.github.com" || r.URL.Path != "/search/issues" || r.URL.Query().Get("q") != "repo:micro/mu is:issue is:open -author:asim" || r.Header.Get("Authorization") != "" {
			t.Fatal("unexpected GitHub request")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"total_count":1,"items":[{"number":42,"user":{"login":"contributor"},"title":"Example","html_url":"https://github.com/micro/mu/issues/42"}]}`))}, nil
	})}
	var got SearchResponse
	q := SearchRequest{Repository: "micro/mu", ExcludeAuthor: "asim"}
	if err := search(ctx, c, &q, &got); err != nil || got.Total != 1 || len(got.Items) != 1 || got.Items[0].Author != "contributor" || got.Items[0].Number != 42 {
		t.Fatal(got, err)
	}
	if search(context.Background(), c, &q, &got) == nil {
		t.Fatal("anonymous access")
	}
	for _, bad := range []SearchRequest{{Repository: "micro/mu is:closed"}, {Repository: "micro/mu", ExcludeAuthor: "user is:pr"}, {Repository: "micro/mu", Kind: "unknown"}, {Repository: "micro/mu", Page: 41}} {
		if search(ctx, c, &bad, &got) == nil {
			t.Fatal(bad)
		}
	}
}

func TestPullRequestSearchFailure(t *testing.T) {
	c := &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Query().Get("q") != "repo:micro/mu is:pr" {
			t.Fatal(r.URL)
		}
		return &http.Response{StatusCode: 403, Body: http.NoBody}, nil
	})}
	if err := search(service.WithAccount(context.Background(), "owner"), c, &SearchRequest{Repository: "micro/mu", Kind: "pr", State: "all"}, &SearchResponse{}); err == nil {
		t.Fatal("failed lookup shown as empty")
	}
}
