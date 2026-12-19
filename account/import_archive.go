package account

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"strings"
)

// Limits include ZIP and manifest overhead in addition to the export's
// uncompressed workspace budget. Validate before applying any store changes.
const (
	maxAccountArchiveEntries = 100000
	maxAccountManifestBytes  = 32 << 20
	// MaxImportArchiveBytes is the largest account export accepted for import.
	// Handlers should allow a small additional multipart envelope, but must not
	// let the uploaded ZIP itself exceed this value.
	MaxImportArchiveBytes = maxAccountExportBytes + 2*maxAccountManifestBytes
)

// ImportArchive is the checked contents of a version-one account export.
// Its source account is informational: it is NOT proof of account ownership
// and must never authorize writes, verification status, balances or grants.
// The caller must keep the backing ReaderAt immutable (e.g. a private temp
// upload) until all staged imports have finished. No ZIP paths are extracted
// to the filesystem.
type ImportArchive struct {
	manifest exportManifest
	entries  map[string]*zip.File
}

// VerifyImportArchive verifies the entire archive before any mutation. Import
// adapters must still validate each record schema and remap ownership and IDs
// using the authenticated destination account, not data from this archive.
func VerifyImportArchive(src io.ReaderAt, size int64) (*ImportArchive, error) {
	if size <= 0 || size > MaxImportArchiveBytes {
		return nil, fmt.Errorf("invalid account archive size")
	}
	zr, err := zip.NewReader(src, size)
	if err != nil {
		return nil, fmt.Errorf("invalid account ZIP: %w", err)
	}
	if len(zr.File) > maxAccountArchiveEntries+1 {
		return nil, fmt.Errorf("too many account archive entries")
	}
	files := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		if !fs.ValidPath(f.Name) || f.Name == "." || strings.ContainsAny(f.Name, "\\\x00") || !f.Mode().IsRegular() || files[f.Name] != nil {
			return nil, fmt.Errorf("invalid or duplicate account archive path %q", f.Name)
		}
		files[f.Name] = f
	}
	mf := files["manifest.json"]
	if mf == nil || mf.UncompressedSize64 > maxAccountManifestBytes {
		return nil, fmt.Errorf("missing or oversized account archive manifest")
	}
	manifestFile, err := mf.Open()
	if err != nil {
		return nil, err
	}
	defer manifestFile.Close()
	decoder := json.NewDecoder(io.LimitReader(manifestFile, maxAccountManifestBytes+1))
	decoder.DisallowUnknownFields()
	var m exportManifest
	if err := decoder.Decode(&m); err != nil {
		return nil, fmt.Errorf("invalid account archive manifest: %w", err)
	}
	// Require exactly one JSON object and consume the ZIP checksum.
	if err := decoder.Decode(new(any)); err != io.EOF {
		return nil, fmt.Errorf("invalid trailing manifest data")
	}
	if m.Schema != 1 || m.Account == "" || len(m.Entries) != len(files)-1 || len(m.Entries) > maxAccountArchiveEntries {
		return nil, fmt.Errorf("unsupported or incomplete account archive manifest")
	}
	delete(files, "manifest.json")
	validated := make(map[string]*zip.File, len(m.Entries))
	var total uint64
	for _, entry := range m.Entries {
		f := files[entry.Path]
		if f == nil || validated[entry.Path] != nil || entry.Size < 0 || uint64(entry.Size) != f.UncompressedSize64 {
			return nil, fmt.Errorf("missing, duplicate or incorrectly sized entry %q", entry.Path)
		}
		if uint64(entry.Size) > maxAccountExportBytes-total {
			return nil, fmt.Errorf("account archive exceeds the workspace size limit")
		}
		total += uint64(entry.Size)
		h := sha256.New()
		reader, err := f.Open()
		if err != nil {
			return nil, err
		}
		// Never trust a ZIP-reported size to bound decompression.
		n, err := io.Copy(h, io.LimitReader(reader, int64(entry.Size)+1))
		closeErr := reader.Close()
		if err != nil || closeErr != nil || n != int64(entry.Size) || !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), entry.SHA256) {
			return nil, fmt.Errorf("account archive checksum or size mismatch for %q", entry.Path)
		}
		validated[entry.Path] = f
	}
	if validated["account/profile.json"] == nil {
		return nil, fmt.Errorf("account archive profile missing")
	}
	return &ImportArchive{manifest: m, entries: validated}, nil
}

// SourceAccount identifies the exported account; it cannot authenticate it.
func (a *ImportArchive) SourceAccount() string { return a.manifest.Account }

// Paths returns a copy of the manifest's verified paths in archive order.
func (a *ImportArchive) Paths() []string {
	paths := make([]string, 0, len(a.manifest.Entries))
	for _, e := range a.manifest.Entries {
		paths = append(paths, e.Path)
	}
	return paths
}

// Open returns a checked entry for staging. Its reader must be consumed and
// closed. The caller must not mutate the backing ZIP after verification.
func (a *ImportArchive) Open(name string) (io.ReadCloser, error) {
	f := a.entries[name]
	if f == nil {
		return nil, fs.ErrNotExist
	}
	return f.Open()
}
