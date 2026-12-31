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
	if strings.Contains(banner, "<script>") || strings.Count(banner, "class=\"mu-feature\"") != 3 || strings.Contains(banner, "/apps/wave") {
		t.Fatal("unexpected banner")
	}
	rows := appShelves(list)
	if strings.Index(rows, "/apps/reel") > strings.Index(rows, "/apps/brief") || !strings.Contains(rows, "Community") || !strings.Contains(rows, "Watch, read and listen") {
		t.Fatal("missing shelves")
	}
	if featuredApps(nil) != "" || appShelves(nil) != "" {
		t.Fatal("empty showcase")
	}
}
