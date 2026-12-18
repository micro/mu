package account

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"mu/internal/auth"
)

func TestAccountExportRequiresIntentAndExcludesCredentials(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "portable-owner"
	auth.SetAccountForTest(&auth.Account{ID: owner, Name: "Portable Owner", Secret: "SECRET-HASH-MUST-NOT-LEAK", Admin: true, Email: "owner@example.test", Created: time.Unix(1, 0)})
	defer auth.RemoveAccountForTest(owner)
	session, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	handler := ExportHandler(ExportJSON("workspace/example.json", func(accountID string) (any, error) {
		return map[string]string{"owner": accountID, "value": "mine"}, nil
	}))
	request := func(method string, csrf bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/account/export", nil)
		r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
		if csrf {
			r.Header.Set("X-CSRF-Token", auth.CSRFToken(r))
		}
		w := httptest.NewRecorder()
		handler(w, r)
		return w
	}
	if w := request(http.MethodGet, false); w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET = %d", w.Code)
	}
	if w := request(http.MethodPost, false); w.Code != http.StatusForbidden {
		t.Fatalf("POST without CSRF = %d", w.Code)
	}
	w := request(http.MethodPost, true)
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "application/zip" || !strings.Contains(w.Header().Get("Content-Disposition"), "mu-portable-owner-") {
		t.Fatalf("export = %d %s %s", w.Code, w.Header().Get("Content-Type"), w.Header().Get("Content-Disposition"))
	}
	archive, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	entries := map[string][]byte{}
	for _, file := range archive.File {
		reader, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(reader)
		reader.Close()
		if err != nil {
			t.Fatal(err)
		}
		entries[file.Name] = content
	}
	if len(entries) != 3 || !bytes.Contains(entries["workspace/example.json"], []byte(`"owner": "portable-owner"`)) {
		t.Fatalf("entries = %#v", entries)
	}
	all := w.Body.String()
	if strings.Contains(all, "SECRET-HASH-MUST-NOT-LEAK") {
		t.Fatal("credential leaked")
	}
	var profile map[string]any
	if err := json.Unmarshal(entries["account/profile.json"], &profile); err != nil {
		t.Fatal(err)
	}
	if profile["id"] != owner || profile["email"] != "owner@example.test" || profile["secret"] != nil || profile["admin"] != nil {
		t.Fatalf("profile = %#v", profile)
	}
	var manifest exportManifest
	if err := json.Unmarshal(entries["manifest.json"], &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.Schema != 1 || manifest.Account != owner || len(manifest.Entries) != 2 || len(manifest.Excluded) == 0 {
		t.Fatalf("manifest = %#v", manifest)
	}
	wantHash := sha256.Sum256(entries["workspace/example.json"])
	var gotHash string
	for _, entry := range manifest.Entries {
		if entry.Path == "workspace/example.json" {
			gotHash = entry.SHA256
		}
	}
	if gotHash != hex.EncodeToString(wantHash[:]) {
		t.Fatalf("manifest hash = %q", gotHash)
	}
}

func TestAccountExportRejectsUnsafeSourcePaths(t *testing.T) {
	acc := &auth.Account{ID: "owner", Name: "Owner"}
	err := writeAccountExport(io.Discard, acc, []ExportSource{func(_ string, emit func(ExportFile) error) error {
		return emit(ExportFile{Path: "../other-account.json", Data: []byte("no")})
	}})
	if err == nil {
		t.Fatal("unsafe path accepted")
	}
}

func TestExportBudgetWriterRejectsBeforeWritingPastLimit(t *testing.T) {
	var out bytes.Buffer
	w := &exportBudgetWriter{writer: &out, remaining: 3}
	if n, err := w.Write([]byte("four")); err == nil || n != 0 || out.Len() != 0 {
		t.Fatalf("oversize write = %d, %v, %q", n, err, out.String())
	}
	if n, err := w.Write([]byte("yes")); err != nil || n != 3 || out.String() != "yes" {
		t.Fatalf("bounded write = %d, %v, %q", n, err, out.String())
	}
}
