package apps

import (
	"os/exec"
	"testing"
)

func TestNotesAutosave(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node unavailable")
	}
	out, err := exec.Command(node, "--test", "static/notes.test.cjs").CombinedOutput()
	if err != nil {
		t.Fatalf("notes autosave: %v\n%s", err, out)
	}
}
