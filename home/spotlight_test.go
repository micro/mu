package home

import (
	"mu/service/apps"
	"strings"
	"testing"
)

func TestStudioShowcase(t *testing.T) {
	a := &apps.App{Name: "Reel", Slug: "reel", AuthorID: "asim", Public: true}
	list := []*apps.App{a}
	if studioShowcase(list, false) != "" {
		t.Fatal("hosted promotion on self-host")
	}
	for i := 0; i < 5; i++ {
		switch i {
		case 1:
			a.Unlisted = true
		case 2:
			a.Unlisted = false
			a.Public = false
		case 3:
			a.Public = true
			a.AuthorID = "other"
		case 4:
			a.AuthorID = "asim"
			a.Price = 10
		}
		got := studioShowcase(list, true)
		if strings.Contains(got, `href="/apps/reel"`) != (i == 0) || strings.Count(got, "<svg") != 6 {
			t.Fatalf("unexpected release links for case %d", i)
		}
	}
}
