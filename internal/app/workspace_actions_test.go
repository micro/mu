package app

import (
	"strings"
	"testing"
)

func TestAdminMore(t *testing.T) {
	if strings.Contains(runtimeNavigation("/home", false), "/admin") {
		t.Fatal("admin link visible")
	}
	_, menu, _ := strings.Cut(runtimeNavigation("/admin", true), `class="runtime-more-links">`)
	if !strings.HasPrefix(menu, `<a href="/admin" aria-current="page"`) {
		t.Fatal(menu)
	}
}
