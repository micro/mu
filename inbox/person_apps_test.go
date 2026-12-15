package inbox

import (
	"mu/internal/auth"
	"mu/service/apps"
	"net/http/httptest"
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
	got := profileHeader(httptest.NewRequest("GET", "/@"+id, nil), &auth.Account{ID: id}, true)
	if !strings.Contains(got, "@"+id+"</h2>") || strings.Contains(got, id+"@") || strings.Contains(got, ">mail<") {
		t.Fatal(got)
	}
}

func TestProfileHeaderControls(t *testing.T) {
	person := &auth.Account{ID: "test-maker", Name: "<Creator>", Avatar: "data:image/jpeg;base64,abcd"}
	r := httptest.NewRequest("GET", "/@test-maker", nil)
	for _, own := range []bool{true, false} {
		header := profileHeader(r, person, own)
		if !strings.Contains(header, "&lt;Creator&gt;") || strings.Count(header, "@test-maker</span>") != 1 {
			t.Fatal(header)
		}
		for _, control := range []string{"Edit profile", "profile-status", person.Avatar} {
			if strings.Contains(header, control) != own {
				t.Fatalf("unexpected %s for own=%t", control, own)
			}
		}
		card := profileApps([]*apps.App{{Slug: "example", Public: true}}, own)
		if !strings.Contains(card, `class="section-card-head"><h2>Apps</h2>`) || strings.Contains(card, "Manage apps") != own {
			t.Fatal(card)
		}
	}
}
