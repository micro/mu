package server

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"mu/account"
	"mu/internal/auth"
	"mu/internal/data"
	internalfiles "mu/internal/files"
	internalnotes "mu/internal/notes"
	"mu/internal/userdb"
)

func TestAccountExportSourcesKeepRecordsAndBlobsOwnerScoped(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner, other = "export-source-owner", "export-source-other"
	auth.SetAccountForTest(&auth.Account{ID: owner, Name: "Owner"})
	auth.SetAccountForTest(&auth.Account{ID: other, Name: "Other"})
	defer auth.RemoveAccountForTest(owner)
	defer auth.RemoveAccountForTest(other)
	const restored = "export-source-restored"
	defer internalnotes.Clear(owner)
	defer internalnotes.Clear(other)
	defer internalnotes.Clear(restored)
	internalnotes.Add(owner, "Voice note", "OWNER-NOTE")
	internalnotes.Add(other, "Voice note", "OTHER-NOTE")
	if _, err := userdb.Create("apps/planner", owner, "items", map[string]any{"text": "OWNER-RECORD"}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := userdb.Create("apps/planner", other, "items", map[string]any{"text": "OTHER-RECORD"}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := userdb.Create("sms", owner, "codes", map[string]any{"code": "LIVE-CODE"}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := userdb.Create("agents", owner, "agents", map[string]any{"name": "Helper", "pay_secret": "AGENT-PAY-SECRET", "connections": []any{[]any{map[string]any{"access_token": "NESTED-ACCESS-TOKEN"}}}}, false); err != nil {
		t.Fatal(err)
	}
	ownerFile, err := internalfiles.Put(owner, "owner.txt", "text/plain", "OWNER-FILE", "text")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := internalfiles.Put(other, "other.txt", "text/plain", "OTHER-FILE", "text"); err != nil {
		t.Fatal(err)
	}
	if err := data.SaveJSON("apps/planner/"+owner+".json", map[string]any{"draft": "OWNER-APP-STATE", "connections": []any{map[string]any{"access_token": "APP-STORE-TOKEN"}}}); err != nil {
		t.Fatal(err)
	}
	if err := data.SaveJSON("apps/planner/"+other+".json", map[string]any{"draft": "OTHER-APP-STATE"}); err != nil {
		t.Fatal(err)
	}
	session, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, "/account/export", nil)
	r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
	r.Header.Set("X-CSRF-Token", auth.CSRFToken(r))
	w := httptest.NewRecorder()
	account.ExportHandler(accountExportSources()...)(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("export = %d %s", w.Code, w.Body.String())
	}
	checked, err := account.VerifyImportArchive(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	if err != nil {
		t.Fatalf("full workspace export must pass import validation: %v", err)
	}
	if checked.SourceAccount() != owner {
		t.Fatalf("archive source account: %q", checked.SourceAccount())
	}
	// Exercise the first canonical import adapter through the same archive
	// format. The destination is explicitly selected, never read from ZIP.
	noteFile, err := checked.Open("workspace/notes.json")
	if err != nil {
		t.Fatal(err)
	}
	var received []internalnotes.Entry
	err = json.NewDecoder(noteFile).Decode(&received)
	noteFile.Close()
	if err != nil || len(received) != 1 || received[0].SourceThread != "" {
		t.Fatalf("unexpected note export: %v %v", received, err)
	}
	if n, err := internalnotes.Restore(restored, received); err != nil || n != 1 {
		t.Fatalf("note restore: %d, %v", n, err)
	}
	if internalnotes.Get(restored, "Voice note") != "OWNER-NOTE" || internalnotes.Get(other, "Voice note") != "OTHER-NOTE" {
		t.Fatal("note restore crossed account boundary")
	}
	if n, err := internalnotes.Restore(restored, received); err != nil || n != 0 {
		t.Fatalf("repeat restore: %d, %v", n, err)
	}
	if n, err := restoreExportedFiles(restored, checked); err != nil || n != 1 {
		t.Fatalf("file restore: %d, %v", n, err)
	}
	restoredFiles := internalfiles.List(restored)
	if len(restoredFiles) != 1 {
		t.Fatalf("restored files: %+v", restoredFiles)
	}
	restoredFile, restoredContent, err := internalfiles.Get(restored, restoredFiles[0].ID)
	if err != nil || restoredFile.ID == ownerFile.ID || restoredFile.Owner != restored || restoredFile.Public || string(restoredContent) != "OWNER-FILE" {
		t.Fatalf("restored file: %+v %q %v", restoredFile, restoredContent, err)
	}
	if n, err := restoreExportedFiles(restored, checked); err != nil || n != 0 {
		t.Fatalf("repeat file restore: %d, %v", n, err)
	}
	archive, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	var combined strings.Builder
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
		combined.WriteString(file.Name)
		combined.Write(content)
	}
	got := combined.String()
	if !strings.Contains(got, "OWNER-RECORD") || !strings.Contains(got, "OWNER-FILE") || !strings.Contains(got, "owner.txt") || !strings.Contains(got, "OWNER-APP-STATE") {
		t.Fatal("owner data missing")
	}
	for _, leaked := range []string{"OTHER-RECORD", "OTHER-FILE", "other.txt", "OTHER-APP-STATE", other, "OTHER-NOTE", "LIVE-CODE", "AGENT-PAY-SECRET", "NESTED-ACCESS-TOKEN", "APP-STORE-TOKEN"} {
		if strings.Contains(got, leaked) {
			t.Fatalf("cross-account data leaked: %s", leaked)
		}
	}
	if !strings.Contains(got, `"pay_secret": "[EXCLUDED]"`) {
		t.Fatal("credential field was not explicitly excluded")
	}
	if !strings.Contains(got, `"access_token": "[EXCLUDED]"`) {
		t.Fatal("nested credential field was not explicitly excluded")
	}
}
