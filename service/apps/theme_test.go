package apps

import (
	"strings"
	"testing"
)

func TestThemeIsSharedByHostedAndStandaloneApps(t *testing.T) {
	js := themeScript()
	if !strings.Contains(js, "window.mu.ui") || !strings.Contains(js, "mu-panel") || strings.Contains(js, "fetch(") {
		t.Fatal("theme must provide local UI primitives without account calls")
	}
	if !strings.Contains(themeShim(), js) {
		t.Fatal("hosted theme diverges")
	}
}
