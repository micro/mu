package app

import (
	"strings"
	"testing"
)

func TestAdminOutsideWorkspaceNavigation(t *testing.T) {
	for _, path := range []string{"/home", "/admin", "/admin/log"} {
		if strings.Contains(runtimeNavigation(path), "/admin") {
			t.Fatalf("duplicate Admin destination on %s", path)
		}
	}
}
