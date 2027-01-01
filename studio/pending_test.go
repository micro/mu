package studio

import (
	"mu/service/apps"
	"strings"
	"testing"
)

func TestStudioPending(t *testing.T) {
	items := []apps.SavedApp{{Name: "Later", Visibility: "Public"}, {Name: "First", Visibility: "Pending review", ReleaseToken: "revision"}}
	body := releaseProjects(items)
	if !strings.Contains(body, "Pending review (1)") || strings.Index(body, "First") > strings.Index(body, "Later") || strings.Count(body, ">Review</span>") != 1 || strings.Contains(body, "revision") {
		t.Fatal(body)
	}
	if strings.Contains(body, "Publish now") {
		t.Fatal("admin controls exposed")
	}
}
