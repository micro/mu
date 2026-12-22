package app

import (
	"os/exec"
	"testing"
)

func TestReadingShare(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node unavailable")
	}
	if out, err := exec.Command(node, "--test", "reading_share.test.cjs").CombinedOutput(); err != nil {
		t.Fatalf("reading share: %v\n%s", err, out)
	}
}
