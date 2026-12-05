package home

import (
	"mu/internal/auth"
	"mu/service/apps"
	"strings"
	"testing"
)

func TestWorkspaceOnlyOffersOwnedFreeApps(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "home-workspace-owner"
	for _, id := range []string{owner, "someone-else"} {
		auth.SetAccountForTest(&auth.Account{ID: id, Name: id})
		defer auth.RemoveAccountForTest(id)
	}
	for _, a := range []struct {
		owner, slug, name string
		price             int
	}{
		{owner, "workspace-free", "<Maths>", 0},
		{"someone-else", "workspace-secret", "Private secret", 0},
		{owner, "workspace-paid", "Paid exercise", 100},
	} {
		if _, err := apps.CreateApp(a.owner, a.name, a.slug, "", "", "<p>Exercise</p>", "", a.price, false, ""); err != nil {
			t.Fatal(err)
		}
	}
	body := workspace(owner, "<form>Assistant</form>")
	for _, want := range []string{"workspace-free", "&lt;Maths&gt;", "<form>Assistant</form>", `<a href="/apps/workspace-free"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing %q", want)
		}
	}
	for _, secret := range []string{"workspace-secret", "Private secret", "workspace-paid", "<Maths>", "<iframe", "<dialog", "?widget=1"} {
		if strings.Contains(body, secret) {
			t.Fatalf("unexpected %q", secret)
		}
	}
	if strings.Index(body, "data-home-app=") > strings.Index(body, "data-home-prompt") {
		t.Fatal("apps should appear before the assistant")
	}
	empty := workspace("workspace-empty-owner", "Assistant")
	if strings.Contains(empty, "workspace-free") || !strings.Contains(empty, `href="/apps">Browse apps`) {
		t.Fatal("empty collection is not isolated")
	}
}
