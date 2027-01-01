package studio

import (
	"mu/service/apps"
	"strings"
	"testing"
)

func TestStudioPending(t *testing.T) {
	items := []apps.SavedApp{{Name: "Later", Visibility: "Public"}, {Name: "First", Visibility: "Pending review", ReleaseToken: "revision"}}
	projects := releaseProjects(items)
	if strings.Contains(projects, "First") || !strings.Contains(projects, "Later") {
		t.Fatal(projects)
	}
	body := projectList(items, true)
	if !strings.Contains(body, "Pending review (1)") || strings.Contains(body, "Later") || !strings.Contains(body, "First") || strings.Count(body, ">Review</span>") != 1 || strings.Contains(body, "revision") {
		t.Fatal(body)
	}
	if strings.Contains(body, "Publish now") {
		t.Fatal("admin controls exposed")
	}
}

func TestStudioDecisionControls(t *testing.T) {
	item := apps.SavedApp{Name: "Story Time", Slug: "story-time-library", Visibility: "Pending review", ReleaseToken: "current", DraftToken: "current"}
	body := decisions(item, true, "csrf", nil)
	for _, want := range []string{"Preview", "Approve and publish", "Needs changes", `value="current"`} {
		if !strings.Contains(body, want) {
			t.Fatal(body)
		}
	}
	if strings.Contains(body, "Manage") || strings.Contains(decisions(item, false, "", nil), "Approve and publish") {
		t.Fatal("unexpected release action")
	}
	item.ReleaseToken = ""
	body = decisions(item, true, "", nil)
	if !strings.Contains(body, "moderation report") || strings.Contains(body, "Approve and publish") || !strings.Contains(body, "Needs changes") {
		t.Fatal(body)
	}
}

func TestCatalogueLinks(t *testing.T) {
	if !strings.Contains(catalogue(), "starter=scout") || !strings.Contains(tabs("catalogue"), `href="/studio?view=catalogue" aria-current="page"`) {
		t.Fatal("missing catalogue")
	}
}

func TestProjectDestinations(t *testing.T) {
	item := apps.SavedApp{Slug: "scout", Launches: 12}
	for _, body := range []string{projectRow(item), decisions(item, false, "", nil)} {
		if !strings.Contains(body, `href="/apps/scout"`) || !strings.Contains(body, "Preview app") {
			t.Fatal(body)
		}
	}
	if !strings.Contains(projectRow(item), "View project") || !strings.Contains(decisions(item, false, "", nil), "Opens by others: 12") {
		t.Fatal("missing project action or usage")
	}
	if !strings.Contains(catalogue(), "starter=atlas") || !strings.Contains(catalogue(), "Use template") {
		t.Fatal("missing catalogue actions")
	}
}
