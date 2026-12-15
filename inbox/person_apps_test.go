package inbox

import (
	"mu/internal/auth"
	"mu/service/apps"
	"strings"
	"testing"
)

func TestProfileAppVisibility(t *testing.T) {
	for _, tc := range []struct{ public, unlisted, want bool }{{false, false, false}, {false, true, false}, {true, true, false}, {true, false, true}} {
		a := &apps.App{Slug: "profile-visibility-test", Public: tc.public, Unlisted: tc.unlisted}
		if profileAppVisible(a, false) != tc.want {
			t.Errorf("visitor visibility for %+v", tc)
		}
		if !profileAppVisible(a, true) {
			t.Error("owner should see own app")
		}
	}
}
func TestProfileAppsEscapeAndLabel(t *testing.T) {
	got := profileApps([]*apps.App{{Slug: "my-app", Name: "<private>", Public: false}}, true)
	if !strings.Contains(got, "&lt;private&gt;") || !strings.Contains(got, "Private") || !strings.Contains(got, `href="/apps/my-app"`) {
		t.Fatal(got)
	}
	if profileApps(nil, false) != "" {
		t.Fatal("empty visitor section")
	}
}

func TestUnlistedProfileAppLabel(t *testing.T) {
	got := profileApps([]*apps.App{{Slug: "shared-app", Name: "Shared", Public: false, Unlisted: true}}, true)
	if !strings.Contains(got, ">Unlisted</small>") || strings.Contains(got, ">Private</small>") {
		t.Fatal(got)
	}
}

func TestProfileHandleOmitsMailbox(t *testing.T) {
	const id = "profile-test"
	auth.SetAccountForTest(&auth.Account{ID: id, Approved: true})
	defer auth.RemoveAccountForTest(id)
	got := profileHandle(id)
	if !strings.Contains(got, "@"+id+"</code>") || strings.Contains(got, id+"@") || strings.Contains(got, ">mail<") {
		t.Fatal(got)
	}
}
