package apps

import (
	"os/exec"
	"testing"
)

func TestLearningSDK(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("Node is required for SDK behaviour tests")
	}
	out, err := exec.Command(node, "--test", "static/learning.test.cjs").CombinedOutput()
	if err != nil {
		t.Fatalf("learning SDK: %v\n%s", err, out)
	}
}
