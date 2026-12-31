package studio

import (
	"mu/service/apps"
	"strings"
	"testing"
)

func TestProjectReleaseState(t *testing.T) {
	for status, label := range map[string]string{"Pending review": "Review status", "Private": "Publish", "Public": "Manage listing", "Hidden": "Manage release"} {
		body := myApps([]apps.SavedApp{{Name: "A", Slug: "a", Visibility: status, Launches: 7, ListingGaps: []string{"icon"}}}, "")
		for _, want := range []string{status, label, "7 launches", "Missing icon", "/apps/a/share"} {
			if !strings.Contains(body, want) {
				t.Fatal(want)
			}
		}
	}
}
