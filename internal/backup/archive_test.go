package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestArchiveRoundTripVerifiesAndRestoresToNewDirectory(t *testing.T) {
	home := t.TempDir()
	writeFixture(t, filepath.Join(home, "data", "accounts.json"), `[{"id":"one"}]`)
	writeFixture(t, filepath.Join(home, "data", "index.db"), "sqlite fixture")
	writeFixture(t, filepath.Join(home, "data", "accounts.json.prev"), "old")
	writeFixture(t, filepath.Join(home, "keys", "mail.key"), "private fixture")
	writeFixture(t, filepath.Join(home, ".env"), "MU_DOMAIN=example.test")

	var archive bytes.Buffer
	manifest, err := createArchive(home, &archive)
	if err != nil {
		t.Fatal(err)
	}
	if len(manifest.Files) != 4 {
		t.Fatalf("manifest files = %d, want data, index and key: %+v", len(manifest.Files), manifest.Files)
	}

	verified, err := VerifyArchive(bytes.NewReader(archive.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if len(verified.Files) != len(manifest.Files) {
		t.Fatalf("verified %d files, want %d", len(verified.Files), len(manifest.Files))
	}

	destination := filepath.Join(t.TempDir(), "restored")
	restored, err := RestoreArchive(bytes.NewReader(archive.Bytes()), destination)
	if err != nil {
		t.Fatal(err)
	}
	if len(restored.Files) != 4 {
		t.Fatalf("restored %d files", len(restored.Files))
	}
	for path, want := range map[string]string{
		"data/accounts.json": `[{"id":"one"}]`,
		"data/index.db":      "sqlite fixture",
		"keys/mail.key":      "private fixture",
		".env":               "MU_DOMAIN=example.test",
	} {
		got, err := os.ReadFile(filepath.Join(destination, filepath.FromSlash(path)))
		if err != nil || string(got) != want {
			t.Fatalf("%s = %q, %v; want %q", path, got, err, want)
		}
	}
	if _, err := os.Stat(filepath.Join(destination, "data", "accounts.json.prev")); !os.IsNotExist(err) {
		t.Fatalf("previous copy restored: %v", err)
	}
}

func TestArchiveUsesConsistentIndexSnapshot(t *testing.T) {
	home := t.TempDir()
	writeFixture(t, filepath.Join(home, "data", "accounts.json"), "[]")
	writeFixture(t, filepath.Join(home, "data", "index.db"), "live")
	previous := IndexSnapshot
	IndexSnapshot = func(path string) error { return os.WriteFile(path, []byte("snapshot"), 0600) }
	t.Cleanup(func() { IndexSnapshot = previous })

	var archive bytes.Buffer
	if _, err := createArchive(home, &archive); err != nil {
		t.Fatal(err)
	}
	destination := filepath.Join(t.TempDir(), "restored")
	if _, err := RestoreArchive(bytes.NewReader(archive.Bytes()), destination); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(destination, "data", "index.db"))
	if err != nil || string(got) != "snapshot" {
		t.Fatalf("index = %q, %v", got, err)
	}
}

func TestVerifyRejectsChangedContent(t *testing.T) {
	manifest := Manifest{
		Format:  archiveFormat,
		Created: time.Now().UTC(),
		Files: []ManifestEntry{{
			Path: "data/accounts.json", Size: 7,
			SHA256: strings.Repeat("0", sha256.Size*2),
		}},
	}
	archive := testArchive(t, map[string]string{"data/accounts.json": "changed"}, manifest)
	if _, err := VerifyArchive(bytes.NewReader(archive)); err == nil || !strings.Contains(err.Error(), "verification failed") {
		t.Fatalf("verification error = %v", err)
	}
}

func TestRestoreRejectsUnsafeOrExistingDestination(t *testing.T) {
	content := "private"
	sum := sha256.Sum256([]byte(content))
	manifest := Manifest{Format: archiveFormat, Created: time.Now().UTC(), Files: []ManifestEntry{{
		Path: "../keys/mail.key", Size: int64(len(content)), SHA256: hex.EncodeToString(sum[:]),
	}}}
	unsafe := testArchive(t, map[string]string{"../keys/mail.key": content}, manifest)
	if _, err := RestoreArchive(bytes.NewReader(unsafe), filepath.Join(t.TempDir(), "new")); err == nil || !strings.Contains(err.Error(), "unsafe path") {
		t.Fatalf("unsafe path error = %v", err)
	}

	home := t.TempDir()
	writeFixture(t, filepath.Join(home, "data", "accounts.json"), "[]")
	var archive bytes.Buffer
	if _, err := createArchive(home, &archive); err != nil {
		t.Fatal(err)
	}
	existing := t.TempDir()
	if _, err := RestoreArchive(bytes.NewReader(archive.Bytes()), existing); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("existing destination error = %v", err)
	}

	previous := Home
	Home = func() string { return home }
	t.Cleanup(func() { Home = previous })
	inside := filepath.Join(home, "restore-test")
	if _, err := RestoreArchive(bytes.NewReader(archive.Bytes()), inside); err == nil || !strings.Contains(err.Error(), "outside the live") {
		t.Fatalf("live destination error = %v", err)
	}
}

func writeFixture(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func testArchive(t *testing.T, files map[string]string, manifest Manifest) []byte {
	t.Helper()
	var out bytes.Buffer
	gz := gzip.NewWriter(&out)
	tw := tar.NewWriter(gz)
	for path, content := range files {
		if err := tw.WriteHeader(&tar.Header{Name: path, Mode: 0600, Size: int64(len(content))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	encoded, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := tw.WriteHeader(&tar.Header{Name: manifestName, Mode: 0600, Size: int64(len(encoded))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(encoded); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}
