package app

import (
	"strings"
	"testing"
)

func TestAdminNavigation(t *testing.T) {
	if strings.Contains(runtimeNavigation("/admin", false), "/admin") {
		t.Fatal("admin exposed")
	}
	for _, path := range []string{"/admin", "/admin/log?view=mail"} {
		nav := runtimeNavigation(path, true)
		desktop, more, ok := strings.Cut(nav, `class="runtime-more-links">`)
		for _, part := range []string{desktop, more} {
			if !ok || strings.Count(part, `href="/admin" aria-current="page"`) != 1 {
				t.Fatal(nav)
			}
		}
		if !strings.Contains(desktop, `href="/admin" aria-current="page" class="runtime-desktop"`) {
			t.Fatal(nav)
		}
	}
}
