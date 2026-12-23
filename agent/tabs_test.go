package agent

import (
	"strings"
	"testing"
)

func TestAgentDirectoryOpensConversations(t *testing.T) {
	t.Setenv("MU_CATALOGUE_DIR", "builtin:xyz")
	rows := publicDirectory("Arabic Tutor")
	if !strings.Contains(rows, `href="/agent/xyz.arabic-tutor"`) || strings.Contains(rows, "/studio") ||
		strings.Contains(rows, "view-tabs") || strings.Contains(rows, ">Agent catalogue<") {
		t.Fatal(rows)
	}
	if strings.Contains(agentSearch("<script>"), "<script>") {
		t.Fatal("unsafe search")
	}
}
