package account

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"io/fs"
	"testing"

	"mu/internal/auth"
)

func TestVerifyImportArchiveAcceptsActualExport(t *testing.T) {
	var buf bytes.Buffer
	acc := &auth.Account{ID: "source-owner", Name: "Source"}
	err := writeAccountExport(&buf, acc, []ExportSource{
		ExportJSON("workspace/notes.json", func(owner string) (any, error) {
			return []string{"A note from " + owner}, nil
		}),
		func(_ string, emit func(ExportFile) error) error {
			return emit(ExportFile{Path: "files/id/example.txt", Data: []byte("file contents")})
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	a, err := VerifyImportArchive(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	if a.SourceAccount() != "source-owner" || len(a.Paths()) != 3 {
		t.Fatalf("unexpected source or paths: %q %v", a.SourceAccount(), a.Paths())
	}
	r, err := a.Open("files/id/example.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	got, err := io.ReadAll(r)
	if err != nil || string(got) != "file contents" {
		t.Fatalf("file: %q %v", got, err)
	}
	if _, err := a.Open("../other-account"); err != fs.ErrNotExist {
		t.Fatalf("unlisted entry accepted: %v", err)
	}
}

func TestVerifyImportArchiveRejectsTampering(t *testing.T) {
	goodEntry := func(path, content string) exportManifestEntry {
		digest := sha256.Sum256([]byte(content))
		return exportManifestEntry{Path: path, Size: len(content), SHA256: hex.EncodeToString(digest[:])}
	}
	type fixture struct {
		name, data string
		mode       fs.FileMode
	}
	profile := fixture{name: "account/profile.json", data: `{"id":"source"}`}
	note := fixture{name: "workspace/notes.json", data: `["note"]`}
	good := exportManifest{Schema: 1, Account: "source", Entries: []exportManifestEntry{goodEntry(profile.name, profile.data), goodEntry(note.name, note.data)}}
	for _, tc := range []struct {
		name   string
		files  []fixture
		change func(*exportManifest)
	}{
		{"checksum", []fixture{profile, {name: note.name, data: `["evil"]`}}, nil},
		{"size", []fixture{profile, {name: note.name, data: `["longer"]`}}, nil},
		{"unlisted", []fixture{profile, note, {name: "extra.json", data: "x"}}, nil},
		{"missing", []fixture{profile}, nil},
		{"duplicate zip entry", []fixture{profile, note, note}, nil},
		{"duplicate manifest entry", []fixture{profile, note}, func(m *exportManifest) { m.Entries[1] = m.Entries[0] }},
		{"parent path", []fixture{profile, {name: "../other", data: "x"}}, nil},
		{"absolute path", []fixture{profile, {name: "/other", data: "x"}}, nil},
		{"backslash", []fixture{profile, {name: `workspace\notes.json`, data: "x"}}, nil},
		{"symlink", []fixture{profile, {name: note.name, data: note.data, mode: fs.ModeSymlink | 0777}}, nil},
		{"unknown schema", []fixture{profile, note}, func(m *exportManifest) { m.Schema = 2 }},
		{"negative length", []fixture{profile, note}, func(m *exportManifest) { m.Entries[1].Size = -1 }},
		{"missing profile", []fixture{note}, func(m *exportManifest) { m.Entries = m.Entries[1:] }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			zw := zip.NewWriter(&buf)
			for _, f := range tc.files {
				header := &zip.FileHeader{Name: f.name, Method: zip.Deflate}
				header.SetMode(f.mode)
				writer, err := zw.CreateHeader(header)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := io.WriteString(writer, f.data); err != nil {
					t.Fatal(err)
				}
			}
			manifest := good
			manifest.Entries = append([]exportManifestEntry(nil), good.Entries...)
			if tc.change != nil {
				tc.change(&manifest)
			}
			w, err := zw.Create("manifest.json")
			if err != nil {
				t.Fatal(err)
			}
			if err := json.NewEncoder(w).Encode(manifest); err != nil {
				t.Fatal(err)
			}
			if err := zw.Close(); err != nil {
				t.Fatal(err)
			}
			if _, err := VerifyImportArchive(bytes.NewReader(buf.Bytes()), int64(buf.Len())); err == nil {
				t.Fatal("invalid archive accepted")
			}
		})
	}
}

func TestVerifyImportArchiveRejectsOversizedUpload(t *testing.T) {
	if _, err := VerifyImportArchive(bytes.NewReader(nil), MaxImportArchiveBytes+1); err == nil {
		t.Fatal("oversized upload accepted")
	}
}
