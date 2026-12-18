package cli

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mu/internal/backup"
	"mu/internal/settings"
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

func TestCreateBackupLoadsSavedObjectStoreConfiguration(t *testing.T) {
	const key = "files/alice/saved-config-fixture"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("list-type") == "2" {
			w.Header().Set("Content-Type", "application/xml")
			if r.URL.Query().Get("prefix") == "files/" {
				fmt.Fprintf(w, "<ListBucketResult><Contents><Key>%s</Key></Contents><IsTruncated>false</IsTruncated></ListBucketResult>", key)
			} else {
				fmt.Fprint(w, "<ListBucketResult><IsTruncated>false</IsTruncated></ListBucketResult>")
			}
			return
		}
		if r.URL.Path == "/bucket/"+key {
			w.Write([]byte("saved settings were loaded")) //nolint:errcheck
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()

	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, key := range []string{"S3_ENDPOINT", "S3_BUCKET", "S3_REGION", "S3_ACCESS_KEY_ID", "S3_SECRET_ACCESS_KEY"} {
		t.Setenv(key, "")
	}
	root := filepath.Join(home, ".mu")
	dataDir := filepath.Join(root, "data")
	if err := os.MkdirAll(dataDir, 0700); err != nil {
		t.Fatal(err)
	}
	configuration := map[string]string{
		"S3_ENDPOINT": server.URL, "S3_BUCKET": "bucket", "S3_REGION": "test-region",
		"S3_ACCESS_KEY_ID": "fixture-access", "S3_SECRET_ACCESS_KEY": "fixture-secret",
	}
	encoded, _ := json.Marshal(configuration)
	if err := os.WriteFile(filepath.Join(dataDir, "settings.json"), encoded, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "accounts.json"), []byte("[]"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.WriteFile(filepath.Join(dataDir, "settings.json"), []byte("{}"), 0600)
		settings.Load()
	})

	archivePath := filepath.Join(t.TempDir(), "backup.tar.gz")
	if code := createBackup(archivePath); code != 0 {
		t.Fatalf("createBackup exit code = %d", code)
	}
	f, err := os.Open(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	manifest, err := backup.VerifyArchive(f)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, entry := range manifest.Files {
		if entry.Path == "data/"+key {
			found = true
		}
	}
	if !found {
		t.Fatalf("portable object missing from manifest: %s", strings.Join(func() []string {
			paths := make([]string, len(manifest.Files))
			for i, entry := range manifest.Files {
				paths[i] = entry.Path
			}
			return paths
		}(), ", "))
	}
}
