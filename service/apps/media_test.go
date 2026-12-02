package apps

import (
	"os/exec"
	"testing"
)

func TestMediaBridge(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node unavailable")
	}
	out, err := exec.Command(node, "--test", "static/media.test.cjs").CombinedOutput()
	if err != nil {
		t.Fatalf("media bridge: %v\n%s", err, out)
	}
}
