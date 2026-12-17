package cli

import (
	"path/filepath"
	"testing"
)

func TestRestoreArgs(t *testing.T) {
	archive, destination, err := restoreArgs([]string{"copy.tar.gz", "--to", "/tmp/restored"})
	if err != nil || archive != "copy.tar.gz" || destination != "/tmp/restored" {
		t.Fatalf("restore args = %q, %q, %v", archive, destination, err)
	}
	if _, _, err := restoreArgs([]string{"copy.tar.gz"}); err == nil {
		t.Fatal("missing destination accepted")
	}
}

func TestPathWithin(t *testing.T) {
	root := filepath.Join(string(filepath.Separator), "srv", "mu")
	if !pathWithin(root, filepath.Join(root, "backup.tar.gz")) {
		t.Fatal("child path not detected")
	}
	if pathWithin(root, filepath.Join(string(filepath.Separator), "srv", "mu-backup.tar.gz")) {
		t.Fatal("prefix sibling treated as child")
	}
}
