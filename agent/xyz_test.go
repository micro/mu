package agent

import (
	"strings"
	"testing"
)

func TestBundledXYZ(t *testing.T) {
	t.Setenv("MU_CATALOGUE_DIR", "builtin:xyz")
	c, err := LoadCatalogue()
	if err != nil || len(c) < 111 {
		t.Fatalf("catalogue size %d, error %v", len(c), err)
	}
	if c["workflow/product-launch"] == nil {
		t.Fatal("missing workflow")
	}
	w, err := loadWorkflow("owner", "agent/product-manager", c)
	if err != nil || !w.Template || len(w.Steps) != 1 || w.Steps[0].Agent != w.Ref {
		t.Fatal(w, err)
	}
	if _, err := loadWorkflow("", w.Ref, c); err == nil {
		t.Fatal("anonymous run")
	}
	rows := catalogueRows("PRODUCT MANAGER")
	if !strings.Contains(rows, "/agent/xyz.product-manager") || strings.Contains(rows, "/agent/xyz.app-builder") {
		t.Fatal("agent search")
	}
	if strings.Contains(rows, "/studio") || strings.Contains(rows, "/connect") {
		t.Fatal("chat links must stay on the agent")
	}
	id, ok := BySlug("owner", "xyz.product-manager")
	if !ok || Path("owner", id) != "/agent/xyz.product-manager" {
		t.Fatal("agent route", id)
	}
	opts := PlatformOpts(resolveAgent("owner", id))
	if !opts.NoTools || !opts.Public || !opts.anonymousTools || opts.System == "" {
		t.Fatal("portable chat inherited private tools or lost instructions")
	}
	if strings.Contains(catalogueRows("<script>"), "<script>") {
		t.Fatal("unescaped query")
	}
	t.Setenv("MU_CATALOGUE_DIR", t.TempDir())
	if resolveAgent("owner", id) != nil {
		t.Fatal("removed definition resolved")
	}
	if rows := catalogueRows(""); rows != "" {
		t.Fatal("operator catalogue must replace bundled definitions")
	}
}
