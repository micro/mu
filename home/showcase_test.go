package home

import (
	"mu/service/apps"
	"strings"
	"testing"
)

func TestAppShowcase(t *testing.T) {
	var list []apps.Listing
	for i, name := range []string{"Town", "Circles", "Pulse", "Wave", "Brief", "Reel"} {
		slug := strings.ToLower(name)
		tags := "community"
		if i > 2 {
			tags = "news,video"
		}
		list = append(list, apps.Listing{Slug: slug, OpenSlug: slug, Name: name, Description: "<script> example", Price: "Free", Tags: tags, Launches: i})
	}
	banner := featuredApps(list)
	if strings.Contains(banner, "<script>") || strings.Count(banner, "class=\"mu-feature\"") != 1 || strings.Contains(banner, "/apps/wave") {
		t.Fatal("unexpected banner")
	}
	if strings.Contains(banner, "overflow-x") || featuredApps(nil) != "" {
		t.Fatal("unexpected carousel")
	}
	popular, _ := browseApps(list, "Popular")
	if len(popular) != 5 || popular[0].Name != "Reel" || list[0].Name != "Town" {
		t.Fatal("popular order")
	}
	community, _ := browseApps(list, "Community")
	media, choice := browseApps(list, "Watch, read and listen")
	if len(community) != 3 || len(media) != 3 || !strings.Contains(categorySelect(choice), "<option selected>Watch") {
		t.Fatal("category selection")
	}
	all, choice := browseApps(list, "invalid")
	if len(all) != 6 || choice != "" {
		t.Fatal("invalid selection")
	}
}
