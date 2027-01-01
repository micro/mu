package web

import (
	"strings"
	"testing"
)

func TestBoardJobs(t *testing.T) {
	b := jobBoard{"Test", "ashby", "test"}
	rows, e := b.decode(strings.NewReader(`{"jobs":[{"title":"Designer","jobUrl":"https://example.org/a","location":"London","isListed":true},{"title":"Private","jobUrl":"https://example.org/b"},{"title":"No","isListed":true,"jobUrl":"javascript:void(0)"}]}`))
	if e != nil || len(rows) != 1 {
		t.Fatal(e, rows)
	}
	g := jobBoard{"Other", "greenhouse", "other"}
	more, e := g.decode(strings.NewReader(`{"jobs":[{"title":"Product Lead","location":{"name":"UK Remote"},"absolute_url":"https://example.org/c"}]}`))
	if e != nil || len(more) != 1 {
		t.Fatal(e)
	}
	s := jobSnapshot{roles: append(rows, more...)}
	if x := s.search(&JobsRequest{Role: "design,product", Location: "remote,london", Offset: 1}); x.Total != 2 || len(x.Items) != 1 || x.Items[0].Title != "Product Lead" {
		t.Fatal(x)
	}
	if s.search(&JobsRequest{Location: "Paris"}).Total != 0 {
		t.Fatal("incorrect match")
	}
}
