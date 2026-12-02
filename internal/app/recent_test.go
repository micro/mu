package app

import (
	"os/exec"
	"strings"
	"testing"
)

func TestRecentHistory(t *testing.T) {
	node, e := exec.LookPath("node")
	if e != nil {
		t.Skip("node unavailable")
	}
	b, e := exec.Command(node, "--test", "recent.test.cjs").CombinedOutput()
	if e != nil {
		t.Fatalf("recent history: %v\n%s", e, b)
	}
}
func TestRecentContextRequiresAccount(t *testing.T) {
	if RecentContext("") != "" {
		t.Fatal("anonymous history context")
	}
	if !strings.Contains(RecentContext(`a"b`), `a&#34;b`) {
		t.Fatal("account not escaped")
	}
}
