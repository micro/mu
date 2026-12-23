package agent

import (
	"strings"
	"testing"
)

func TestAgentTabsStayOnAgents(t *testing.T) {
	for scheduled, target := range map[bool]string{false: "/agents", true: "/agents?view=scheduled"} {
		tabs := scheduledTabs(scheduled)
		if strings.Count(tabs, "href=") != 2 || !strings.Contains(tabs, `href="/agents"`) ||
			!strings.Contains(tabs, `href="/agents?view=scheduled"`) ||
			!strings.Contains(tabs, `href="`+target+`" aria-current="page"`) {
			t.Fatal(tabs)
		}
	}
}
