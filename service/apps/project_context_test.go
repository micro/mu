package apps

import (
	"strings"
	"testing"
	"time"
)

func TestProjectSummarySeparatesAppAndContentFreshness(t *testing.T) {
	const slug = "test-studio-video-evidence"
	mutex.Lock()
	old := apps[slug]
	apps[slug] = &App{
		AuthorID: "studio-owner", Slug: slug, Name: "Reel",
		HTML:      "<script>mu.service('video','List',{}); /* private script body */</script>",
		UpdatedAt: time.Date(2027, 1, 1, 9, 0, 0, 0, time.FixedZone("example", 3600)),
		Installs:  12,
	}
	mutex.Unlock()
	t.Cleanup(func() {
		mutex.Lock()
		defer mutex.Unlock()
		if old == nil {
			delete(apps, slug)
		} else {
			apps[slug] = old
		}
	})

	for _, owner := range []string{"", "another-owner"} {
		if ProjectSummary(owner, slug) != "" {
			t.Fatal("project evidence leaked across accounts")
		}
	}
	got := ProjectSummary("studio-owner", slug)
	for _, want := range []string{
		"Saved version 0", "Visibility:", "App record updated: 2027-01-01T08:00:00Z",
		"Recorded launches: 12 (not unique users)", "video.list", "not run history",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
	if strings.Contains(got, "private script body") {
		t.Fatal("project summary included script source")
	}
}
