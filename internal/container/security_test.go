package container

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestShellNetworks(t *testing.T) {
	for _, bad := range []string{"host", "container:other", "default", "unknown"} {
		if _, err := shellNetwork(bad); err == nil {
			t.Fatal(bad)
		}
	}
	for in, want := range map[string]string{"": "none", "none": "none", "bridge": "bridge"} {
		if got, err := shellNetwork(in); err != nil || got != want {
			t.Fatal(in, got, err)
		}
	}
}

func TestLiteralWorkspaceWrite(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("requires POSIX shell")
	}
	root := t.TempDir()
	write := func(name string) error {
		cmd := exec.Command(sh, "-c", workspaceWrite, "write", name)
		cmd.Dir = root
		cmd.Stdin = strings.NewReader("content")
		return cmd.Run()
	}
	name := "one two/-'quoted $name; &"
	if err := write(name); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(root, name)); err != nil || string(b) != "content" {
		t.Fatal(string(b), err)
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(root, "link")); err != nil {
		t.Skip(err)
	}
	for _, bad := range []string{"link/file", "../outside", "/absolute", "."} {
		if write(bad) == nil {
			t.Fatal(bad)
		}
	}
}
