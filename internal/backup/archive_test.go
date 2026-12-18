package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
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

func TestArchiveEmbedsConfiguredObjectStoreDataForLocalRecovery(t *testing.T) {
	const key = "files/alice/recovery-report"
	const content = "portable object-store bytes"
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
			w.Write([]byte(content)) //nolint:errcheck
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()
	t.Setenv("S3_ENDPOINT", server.URL)
	t.Setenv("S3_BUCKET", "bucket")
	t.Setenv("S3_REGION", "test-region")
	t.Setenv("S3_ACCESS_KEY_ID", "fixture-access")
	t.Setenv("S3_SECRET_ACCESS_KEY", "fixture-secret")

	home := t.TempDir()
	writeFixture(t, filepath.Join(home, "data", "accounts.json"), `[{"id":"one"}]`)
	// The object store is authoritative when both copies exist. The archive
	// must stage its current bytes rather than preserve an obsolete fallback.
	writeFixture(t, filepath.Join(home, "data", filepath.FromSlash(key)), "stale local copy")
	var archive bytes.Buffer
	manifest, err := createArchive(home, &archive)
	if err != nil {
		t.Fatal(err)
	}
	for _, note := range manifest.External {
		if strings.Contains(note, "object-store") {
			t.Fatalf("object bytes still reported external: %q", note)
		}
	}
	destination := filepath.Join(t.TempDir(), "restored")
	if _, err := RestoreArchive(bytes.NewReader(archive.Bytes()), destination); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(destination, "data", filepath.FromSlash(key)))
	if err != nil || string(got) != content {
		t.Fatalf("restored object = %q, %v; want %q", got, err, content)
	}
}

type failingStagedObject struct {
	writeErr error
	closed   bool
}

func (*failingStagedObject) Chmod(os.FileMode) error { return nil }
func (f *failingStagedObject) Write([]byte) (int, error) {
	return 3, f.writeErr
}
func (f *failingStagedObject) Close() error {
	f.closed = true
	return nil
}

func TestStageObjectPropagatesPartialWriteFailure(t *testing.T) {
	want := errors.New("disk full")
	file := &failingStagedObject{writeErr: want}
	if err := stageObject(file, []byte("complete object")); !errors.Is(err, want) {
		t.Fatalf("stage error = %v, want %v", err, want)
	}
	if !file.closed {
		t.Fatal("failed staged object was not closed")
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

	outside := t.TempDir()
	linkedHome := filepath.Join(outside, "linked-home")
	if err := os.Symlink(home, linkedHome); err != nil {
		t.Fatal(err)
	}
	throughLink := filepath.Join(linkedHome, "restore-through-link")
	if _, err := RestoreArchive(bytes.NewReader(archive.Bytes()), throughLink); err == nil || !strings.Contains(err.Error(), "outside the live") {
		t.Fatalf("symlinked live destination error = %v", err)
	}
}

func TestArchiveWriterRejectsReaderLimitViolations(t *testing.T) {
	t.Run("file count", func(t *testing.T) {
		files := make([]archiveFile, maxFiles+1)
		if err := validateArchiveFiles(files); err == nil || !strings.Contains(err.Error(), "too many files") {
			t.Fatalf("file count error = %v", err)
		}
	})

	t.Run("file size", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "oversized")
		if err := os.WriteFile(path, nil, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Truncate(path, maxFileBytes+1); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		tw := tar.NewWriter(&out)
		defer tw.Close()
		if _, err := addArchiveFile(tw, path, "data/oversized"); err == nil || !strings.Contains(err.Error(), "unsupported size") {
			t.Fatalf("file size error = %v", err)
		}
	})

	t.Run("manifest size", func(t *testing.T) {
		manifest := Manifest{Format: archiveFormat, Files: make([]ManifestEntry, 40000)}
		for i := range manifest.Files {
			manifest.Files[i] = ManifestEntry{
				Path:   fmt.Sprintf("data/%05d.json", i),
				SHA256: strings.Repeat("0", sha256.Size*2),
			}
		}
		if _, err := encodeManifest(manifest); err == nil || !strings.Contains(err.Error(), "manifest is too large") {
			t.Fatalf("manifest size error = %v", err)
		}
	})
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
