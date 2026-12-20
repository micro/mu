package backup

// A portable, verifiable copy of one Mu instance.
//
// Local snapshots are intentionally ordinary files beside the instance. An
// archive is the copy that can leave the machine: data, the search index and
// the keys needed to read encrypted records. Every archive carries a manifest
// with a checksum for each file. Restore always targets a new directory, so a
// damaged or mistaken archive cannot overwrite a running instance.

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"mu/internal/blob"
)

const (
	manifestName     = "mu-backup-manifest.json"
	archiveFormat    = 1
	maxFiles         = 100000
	maxFileBytes     = int64(16 << 30)
	maxManifestBytes = 4 << 20
)

// Manifest describes exactly what a portable archive contains.
type Manifest struct {
	Format   int             `json:"format"`
	Created  time.Time       `json:"created"`
	Files    []ManifestEntry `json:"files"`
	External []string        `json:"external,omitempty"`
}

// ManifestEntry binds one archive path to its size and contents.
type ManifestEntry struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// CreateArchive writes a portable archive for the configured instance.
func CreateArchive(w io.Writer) (Manifest, error) {
	return createArchive(Home(), w)
}

func createArchive(home string, w io.Writer) (manifest Manifest, err error) {
	gz := gzip.NewWriter(w)
	tw := tar.NewWriter(gz)
	closeWriters := func() error {
		if e := tw.Close(); e != nil {
			return e
		}
		return gz.Close()
	}

	files, cleanup, err := archiveFiles(home)
	if err != nil {
		return Manifest{}, err
	}
	defer cleanup()
	if err := validateArchiveFiles(files); err != nil {
		return Manifest{}, err
	}

	manifest = Manifest{Format: archiveFormat, Created: time.Now().UTC()}
	manifest.External = append(manifest.External, "derived service snapshot cache under ~/.mu/store is rebuilt, not embedded")
	manifest.External = append(manifest.External, "process environment outside ~/.mu is not embedded")
	for _, file := range files {
		entry, err := addArchiveFile(tw, file.path, file.name)
		if err != nil {
			return Manifest{}, err
		}
		manifest.Files = append(manifest.Files, entry)
	}
	encoded, err := encodeManifest(manifest)
	if err != nil {
		return Manifest{}, err
	}
	if err := tw.WriteHeader(&tar.Header{Name: manifestName, Mode: 0600, Size: int64(len(encoded)), ModTime: manifest.Created}); err != nil {
		return Manifest{}, err
	}
	if _, err := tw.Write(encoded); err != nil {
		return Manifest{}, err
	}
	if err := closeWriters(); err != nil {
		return Manifest{}, err
	}
	return manifest, nil
}

type archiveFile struct{ path, name string }

func validateArchiveFiles(files []archiveFile) error {
	if len(files) > maxFiles {
		return fmt.Errorf("backup contains too many files: %d", len(files))
	}
	return nil
}

func encodeManifest(manifest Manifest) ([]byte, error) {
	encoded, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return nil, err
	}
	encoded = append(encoded, '\n')
	if len(encoded) > maxManifestBytes {
		return nil, fmt.Errorf("backup manifest is too large: %d bytes", len(encoded))
	}
	return encoded, nil
}

func archiveFiles(home string) ([]archiveFile, func(), error) {
	var files []archiveFile
	var temporary []string
	cleanup := func() {
		for _, path := range temporary {
			_ = os.Remove(path)
		}
	}

	for _, dirname := range []string{"data", "keys"} {
		root := filepath.Join(home, dirname)
		if _, err := os.Stat(root); os.IsNotExist(err) {
			continue
		} else if err != nil {
			cleanup()
			return nil, func() {}, err
		}
		err := filepath.Walk(root, func(path string, info os.FileInfo, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if info.IsDir() {
				return nil
			}
			if !info.Mode().IsRegular() {
				return fmt.Errorf("backup source is not a regular file: %s", path)
			}
			name := filepath.Base(path)
			if skip(name) {
				return nil
			}
			rel, err := filepath.Rel(home, path)
			if err != nil {
				return err
			}
			files = append(files, archiveFile{path: path, name: filepath.ToSlash(rel)})
			return nil
		})
		if err != nil {
			cleanup()
			return nil, func() {}, err
		}
	}
	envPath := filepath.Join(home, ".env")
	if info, err := os.Stat(envPath); err == nil {
		if !info.Mode().IsRegular() {
			cleanup()
			return nil, func() {}, fmt.Errorf("backup source is not a regular file: %s", envPath)
		}
		files = append(files, archiveFile{path: envPath, name: ".env"})
	} else if !os.IsNotExist(err) {
		cleanup()
		return nil, func() {}, err
	}

	// Object-backed user output is copied into its ordinary local data path.
	// On a restored instance the configured object store remains primary, while
	// blob.Get's local fallback makes this archive independently recoverable if
	// that provider, bucket or credential is unavailable.
	byName := make(map[string]int, len(files))
	for i, file := range files {
		byName[file.name] = i
	}
	err := blob.WalkPortable(func(key string, content []byte) error {
		name := "data/" + strings.TrimPrefix(filepath.ToSlash(key), "/")
		if err := validArchivePath(name); err != nil {
			return err
		}
		if int64(len(content)) > maxFileBytes {
			return fmt.Errorf("object-store backup source has unsupported size: %s", key)
		}
		tmp, err := os.CreateTemp("", "mu-object-backup-*")
		if err != nil {
			return err
		}
		path := tmp.Name()
		err = stageObject(tmp, content)
		if err != nil {
			_ = os.Remove(path)
			return fmt.Errorf("stage object-store backup %s: %w", key, err)
		}
		temporary = append(temporary, path)
		file := archiveFile{path: path, name: name}
		if i, ok := byName[name]; ok {
			files[i] = file
		} else {
			byName[name] = len(files)
			files = append(files, file)
		}
		return nil
	})
	if err != nil {
		cleanup()
		return nil, func() {}, fmt.Errorf("include object-store data: %w", err)
	}

	index := filepath.Join(home, "data", "index.db")
	if _, err := os.Stat(index); err == nil {
		if IndexSnapshot != nil {
			tmp, err := os.CreateTemp("", "mu-index-snapshot-*.db")
			if err != nil {
				cleanup()
				return nil, func() {}, err
			}
			path := tmp.Name()
			if err := tmp.Close(); err != nil {
				cleanup()
				return nil, func() {}, err
			}
			if err := IndexSnapshot(path); err != nil {
				_ = os.Remove(path)
				cleanup()
				return nil, func() {}, fmt.Errorf("snapshot search index: %w", err)
			}
			temporary = append(temporary, path)
			files = append(files, archiveFile{path: path, name: "data/index.db"})
		} else {
			// The CLI creates archives while the server is stopped, so a normal
			// copy is consistent. A running server installs IndexSnapshot.
			files = append(files, archiveFile{path: index, name: "data/index.db"})
		}
	} else if !os.IsNotExist(err) {
		cleanup()
		return nil, func() {}, err
	}

	sort.Slice(files, func(i, j int) bool { return files[i].name < files[j].name })
	if len(files) == 0 {
		cleanup()
		return nil, func() {}, fmt.Errorf("nothing to back up under %s", home)
	}
	return files, cleanup, nil
}

type stagedObject interface {
	Chmod(os.FileMode) error
	Write([]byte) (int, error)
	Close() error
}

func stageObject(file stagedObject, content []byte) (err error) {
	defer func() {
		if closeErr := file.Close(); err == nil {
			err = closeErr
		}
	}()
	if err = file.Chmod(0600); err != nil {
		return err
	}
	_, err = file.Write(content)
	return err
}

func addArchiveFile(tw *tar.Writer, path, name string) (ManifestEntry, error) {
	if err := validArchivePath(name); err != nil {
		return ManifestEntry{}, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return ManifestEntry{}, err
	}
	if !info.Mode().IsRegular() {
		return ManifestEntry{}, fmt.Errorf("backup source is not a regular file: %s", path)
	}
	if info.Size() < 0 || info.Size() > maxFileBytes {
		return ManifestEntry{}, fmt.Errorf("backup source has unsupported size: %s", path)
	}
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0600, Size: info.Size(), ModTime: info.ModTime()}); err != nil {
		return ManifestEntry{}, err
	}
	f, err := os.Open(path)
	if err != nil {
		return ManifestEntry{}, err
	}
	defer f.Close()
	hash := sha256.New()
	if _, err := io.CopyN(io.MultiWriter(tw, hash), f, info.Size()); err != nil {
		return ManifestEntry{}, fmt.Errorf("archive %s: %w", name, err)
	}
	return ManifestEntry{Path: name, Size: info.Size(), SHA256: hex.EncodeToString(hash.Sum(nil))}, nil
}

// VerifyArchive checks paths, sizes and every file checksum.
func VerifyArchive(r io.Reader) (Manifest, error) {
	return consumeArchive(r, "")
}

// RestoreArchive verifies an archive and restores it to a new directory. The
// destination must not exist; restore never overlays live or partial data.
func RestoreArchive(r io.Reader, destination string) (Manifest, error) {
	if strings.TrimSpace(destination) == "" {
		return Manifest{}, fmt.Errorf("restore destination is required")
	}
	abs, err := filepath.Abs(destination)
	if err != nil {
		return Manifest{}, err
	}
	canonicalDestination, err := canonicalWithMissing(abs)
	if err != nil {
		return Manifest{}, err
	}
	live, err := canonicalWithMissing(Home())
	if err != nil {
		return Manifest{}, err
	}
	if within(live, canonicalDestination) {
		return Manifest{}, fmt.Errorf("restore destination must be outside the live Micro directory: %s", abs)
	}
	if _, err := os.Lstat(canonicalDestination); err == nil {
		return Manifest{}, fmt.Errorf("restore destination already exists: %s", abs)
	} else if !os.IsNotExist(err) {
		return Manifest{}, err
	}
	parent := filepath.Dir(canonicalDestination)
	if err := os.MkdirAll(parent, 0700); err != nil {
		return Manifest{}, err
	}
	canonicalParent, err := filepath.EvalSymlinks(parent)
	if err != nil {
		return Manifest{}, err
	}
	canonicalDestination = filepath.Join(canonicalParent, filepath.Base(canonicalDestination))
	if within(live, canonicalDestination) {
		return Manifest{}, fmt.Errorf("restore destination must be outside the live Micro directory: %s", abs)
	}
	if _, err := os.Lstat(canonicalDestination); err == nil {
		return Manifest{}, fmt.Errorf("restore destination already exists: %s", abs)
	} else if !os.IsNotExist(err) {
		return Manifest{}, err
	}
	stage, err := os.MkdirTemp(canonicalParent, ".mu-restore-")
	if err != nil {
		return Manifest{}, err
	}
	defer os.RemoveAll(stage)
	manifest, err := consumeArchive(r, stage)
	if err != nil {
		return Manifest{}, err
	}
	if err := os.Rename(stage, canonicalDestination); err != nil {
		return Manifest{}, err
	}
	return manifest, nil
}

func consumeArchive(r io.Reader, stage string) (Manifest, error) {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return Manifest{}, fmt.Errorf("open backup: %w", err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	seen := map[string]ManifestEntry{}
	var manifest Manifest
	manifestSeen := false
	for count := 0; ; count++ {
		if count > maxFiles {
			return Manifest{}, fmt.Errorf("backup contains too many files")
		}
		header, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return Manifest{}, fmt.Errorf("read backup: %w", err)
		}
		if header.Typeflag != tar.TypeReg && header.Typeflag != tar.TypeRegA {
			return Manifest{}, fmt.Errorf("backup contains unsupported entry %q", header.Name)
		}
		if header.Size < 0 || header.Size > maxFileBytes {
			return Manifest{}, fmt.Errorf("backup entry has unsafe size: %q", header.Name)
		}
		if header.Name == manifestName {
			if manifestSeen {
				return Manifest{}, fmt.Errorf("backup contains more than one manifest")
			}
			manifestSeen = true
			if header.Size > maxManifestBytes {
				return Manifest{}, fmt.Errorf("backup manifest is too large")
			}
			limited := io.LimitReader(tr, maxManifestBytes)
			decoder := json.NewDecoder(limited)
			if err := decoder.Decode(&manifest); err != nil {
				return Manifest{}, fmt.Errorf("read backup manifest: %w", err)
			}
			if err := decoder.Decode(&struct{}{}); err != io.EOF {
				return Manifest{}, fmt.Errorf("backup manifest has trailing content")
			}
			continue
		}
		if manifestSeen {
			return Manifest{}, fmt.Errorf("backup manifest must be the final entry")
		}
		if err := validArchivePath(header.Name); err != nil {
			return Manifest{}, err
		}
		if _, exists := seen[header.Name]; exists {
			return Manifest{}, fmt.Errorf("backup contains duplicate path %q", header.Name)
		}
		hash := sha256.New()
		var out io.Writer = hash
		var file *os.File
		if stage != "" {
			path := filepath.Join(stage, filepath.FromSlash(header.Name))
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				return Manifest{}, err
			}
			file, err = os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if err != nil {
				return Manifest{}, err
			}
			out = io.MultiWriter(hash, file)
		}
		written, copyErr := io.CopyN(out, tr, header.Size)
		if file != nil {
			if closeErr := file.Close(); copyErr == nil {
				copyErr = closeErr
			}
		}
		if copyErr != nil {
			return Manifest{}, fmt.Errorf("read %s: %w", header.Name, copyErr)
		}
		if stage != "" && !header.ModTime.IsZero() {
			path := filepath.Join(stage, filepath.FromSlash(header.Name))
			if err := os.Chtimes(path, header.ModTime, header.ModTime); err != nil {
				return Manifest{}, err
			}
		}
		seen[header.Name] = ManifestEntry{Path: header.Name, Size: written, SHA256: hex.EncodeToString(hash.Sum(nil))}
	}
	if !manifestSeen {
		return Manifest{}, fmt.Errorf("backup manifest is missing")
	}
	if manifest.Format != archiveFormat {
		return Manifest{}, fmt.Errorf("unsupported backup format %d", manifest.Format)
	}
	if len(manifest.Files) != len(seen) {
		return Manifest{}, fmt.Errorf("backup manifest lists %d files; archive contains %d", len(manifest.Files), len(seen))
	}
	listed := map[string]bool{}
	for _, expected := range manifest.Files {
		if listed[expected.Path] {
			return Manifest{}, fmt.Errorf("backup manifest repeats %q", expected.Path)
		}
		listed[expected.Path] = true
		actual, ok := seen[expected.Path]
		if !ok || actual.Size != expected.Size || !strings.EqualFold(actual.SHA256, expected.SHA256) {
			return Manifest{}, fmt.Errorf("backup verification failed for %q", expected.Path)
		}
	}
	return manifest, nil
}

func validArchivePath(name string) error {
	clean := filepath.ToSlash(filepath.Clean(name))
	if name == "" || name != clean || clean == ".." || strings.HasPrefix(clean, "../") || strings.HasPrefix(name, "/") || strings.Contains(name, "\\") {
		return fmt.Errorf("backup contains unsafe path %q", name)
	}
	if name != ".env" && !strings.HasPrefix(name, "data/") && !strings.HasPrefix(name, "keys/") {
		return fmt.Errorf("backup contains unexpected path %q", name)
	}
	return nil
}

func within(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// canonicalWithMissing resolves every existing symlink ancestor and preserves
// the not-yet-created suffix. filepath.EvalSymlinks alone cannot resolve a
// restore destination because safe restore requires that destination not to
// exist yet.
func canonicalWithMissing(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	current := abs
	var missing []string
	for {
		if _, err := os.Lstat(current); err == nil {
			resolved, err := filepath.EvalSymlinks(current)
			if err != nil {
				return "", err
			}
			parts := append([]string{resolved}, missing...)
			return filepath.Join(parts...), nil
		} else if !os.IsNotExist(err) {
			return "", err
		}
		parent := filepath.Dir(current)
		if parent == current {
			return "", fmt.Errorf("could not resolve path %s", abs)
		}
		missing = append([]string{filepath.Base(current)}, missing...)
		current = parent
	}
}
