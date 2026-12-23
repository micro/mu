package admin

import (
	"net/http/httptest"
	"strings"
	"testing"

	"mu/agent/modbot"
	"mu/internal/event"
)

func TestFindCompletedReviewByExactReference(t *testing.T) {
	req := httptest.NewRequest("GET", "/admin/flagged?reference=123", nil)
	rows := []modbot.Review{
		{ID: "1234", Status: "hidden"},
		{ID: "123", Kind: "post", Owner: "test-author", Revision: "r1", Status: "hidden"},
	}
	c := event.PublicationContent{Owner: "test-author", Revision: "r1", Title: "<title>"}
	lookup := func(kind, id string) (event.PublicationContent, bool) {
		if id != "123" || kind != "post" {
			t.Fatal("unexpected lookup", kind, id)
		}
		return c, true
	}
	got := reviewRows(req, rows, "operator", "123", lookup)
	if !strings.Contains(got, "Author test-author") || !strings.Contains(got, "&lt;title&gt;") || strings.Contains(got, "<form") {
		t.Fatal(got)
	}
	c.Owner = "different"
	if strings.Contains(reviewRows(req, rows, "operator", "123", lookup), "test-author") {
		t.Fatal("disclosed superseded review")
	}
}
