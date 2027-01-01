package studio

import (
	"mu/service/apps"
	"strings"
	"testing"
)

func TestProjectReleaseState(t *testing.T) {
	for _, status := range []string{"Pending review", "Private", "Public", "Hidden"} {
		body := projectList([]apps.SavedApp{{Name: "A", Slug: "a", Visibility: status, Launches: 7, ListingGaps: []string{"icon"}}}, status == "Pending review")
		if strings.Count(body, "href=") != 2 || !strings.Contains(body, `href="/apps/a"`) || strings.Contains(body, "<form") || !strings.Contains(body, "7 launches") || !strings.Contains(body, "view=review&amp;slug=a") {
			t.Fatal(body)
		}
		if status == "Pending review" && !strings.Contains(body, "Missing icon") {
			t.Fatal(body)
		}
		if status != "Pending review" && !strings.Contains(body, status) {
			t.Fatal(body)
		}
	}
}
