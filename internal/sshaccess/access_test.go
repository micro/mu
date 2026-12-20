package sshaccess

import "testing"

func TestClientCommands(t *testing.T) {
	t.Setenv("MU_DOMAIN", "example.test")
	t.Setenv("SHELL_SSH_PORT", "off")
	if shell, files, ok := ClientCommands(); ok || shell != "" || files != "" {
		t.Fatal("disabled listener advertised connection commands")
	}
	for _, tc := range []struct{ port, shell, files string }{
		{"127.0.0.1:2222", "ssh -p 2222 you@example.test", "sftp -P 2222 you@example.test"},
		{"22", "ssh you@example.test", "sftp you@example.test"},
	} {
		t.Setenv("SHELL_SSH_PORT", tc.port)
		if shell, files, ok := ClientCommands(); !ok || shell != tc.shell || files != tc.files {
			t.Fatalf("%s: %q %q %t", tc.port, shell, files, ok)
		}
	}
}
