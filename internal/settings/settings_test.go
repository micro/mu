package settings

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadForBackupLeavesMalformedSettingsUntouched(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dataDir := filepath.Join(home, ".mu", "data")
	if err := os.MkdirAll(dataDir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dataDir, "settings.json")
	fixture := []byte(`{"S3_BUCKET":`)
	if err := os.WriteFile(path, fixture, 0600); err != nil {
		t.Fatal(err)
	}
	if err := LoadForBackup(); err == nil {
		t.Fatal("malformed settings accepted")
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != string(fixture) {
		t.Fatalf("settings after backup read = %q, %v", got, err)
	}
	if matches, _ := filepath.Glob(path + ".corrupt.*"); len(matches) != 0 {
		t.Fatalf("backup read quarantined settings: %v", matches)
	}
}
