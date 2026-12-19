package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"strings"

	"mu/account"
	"mu/internal/app"
	"mu/internal/auth"
	internalfiles "mu/internal/files"
	internalnotes "mu/internal/notes"
)

const accountImportFormOverhead = 2 << 20

// AccountImportHandler imports the currently supported, private-by-default
// records from a verified Mu account export. The archive is data, not
// authority: the signed-in destination owns every restored item and imported
// sharing, identity, credentials, grants, schedules and payment state are
// ignored. Import support expands one canonical store at a time rather than
// pretending a partially understood archive is a complete migration.
func AccountImportHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	_, acc, err := auth.RequireSession(r)
	if err != nil {
		app.RedirectToLogin(w, r)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		app.Error(w, r, http.StatusMethodNotAllowed, "Use the Import data form from Account.")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, account.MaxImportArchiveBytes+accountImportFormOverhead)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		app.BadRequest(w, r, "The account archive is missing, invalid or too large.")
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	if !auth.StrictCSRF(r) {
		app.Forbidden(w, r, "Invalid form token")
		return
	}
	if r.PostFormValue("confirm") != "private" {
		app.BadRequest(w, r, "Confirm that imported notes and files should become private data in this account.")
		return
	}
	upload, _, err := r.FormFile("archive")
	if err != nil {
		app.BadRequest(w, r, "Choose a Mu account export ZIP.")
		return
	}
	defer upload.Close()

	staged, err := os.CreateTemp("", "mu-account-import-*.zip")
	if err != nil {
		app.ServerError(w, r, "The account archive could not be staged.")
		return
	}
	stagedName := staged.Name()
	defer func() {
		_ = staged.Close()
		_ = os.Remove(stagedName)
	}()
	size, copyErr := io.Copy(staged, io.LimitReader(upload, account.MaxImportArchiveBytes+1))
	if copyErr != nil || size <= 0 || size > account.MaxImportArchiveBytes {
		app.BadRequest(w, r, "The account archive is invalid or too large.")
		return
	}
	checked, err := account.VerifyImportArchive(staged, size)
	if err != nil {
		app.BadRequest(w, r, "The account archive failed its manifest, size or checksum checks.")
		return
	}

	// Decode and bound every supported store before changing any destination
	// data. Store restores then perform their own conflict and quota preflight.
	notes, err := readExportedNotes(checked)
	if err != nil {
		app.BadRequest(w, r, "The exported notes are invalid: "+err.Error())
		return
	}
	files, err := readExportedFiles(checked)
	if err != nil {
		app.BadRequest(w, r, "The exported files are invalid: "+err.Error())
		return
	}
	if err := internalnotes.ValidateRestore(acc.ID, notes); err != nil {
		app.Error(w, r, http.StatusConflict, "Notes could not be imported: "+err.Error()+" Nothing was changed.")
		return
	}

	fileCount, err := internalfiles.Restore(acc.ID, files)
	if err != nil {
		app.Error(w, r, http.StatusConflict, "Files could not be imported: "+err.Error()+" Nothing was overwritten; matching imports are safe to retry.")
		return
	}
	noteCount, err := internalnotes.Restore(acc.ID, notes)
	if err != nil {
		app.Error(w, r, http.StatusConflict, "Notes could not be imported: "+err.Error()+" Files already imported are private and a retry will skip them.")
		return
	}

	body := fmt.Sprintf(`<div class="page-stack"><p role="status"><strong>Import complete.</strong></p><p>Added %d notes and %d files to this account. Existing matching items were left unchanged.</p><p>Imported items are private. Account identity, credentials, connections, sharing, schedules and payment records were not imported.</p><div class="form-actions"><a class="btn" href="/account#data">Back to Account</a><a href="/home?view=library">Open Library</a></div></div>`, noteCount, fileCount)
	app.Respond(w, r, app.Response{Title: "Import complete", Description: "Mu account data import", HTML: app.EditorPage("/account#data", "Account", body)})
}

func readExportedNotes(archive *account.ImportArchive) ([]internalnotes.Entry, error) {
	entry, err := archive.Open("workspace/notes.json")
	if err != nil {
		return nil, err
	}
	defer entry.Close()
	decoder := json.NewDecoder(io.LimitReader(entry, 16<<20))
	decoder.DisallowUnknownFields()
	var notes []internalnotes.Entry
	if err := decoder.Decode(&notes); err != nil {
		return nil, err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return nil, fmt.Errorf("invalid trailing note data")
	}
	if len(notes) > internalnotes.MaxPerUser {
		return nil, fmt.Errorf("note archive exceeds the account limit")
	}
	// Conversation IDs and access cannot be inferred from an archive. The note
	// itself remains useful without silently reconnecting it to a thread.
	for i := range notes {
		notes[i].SourceThread = ""
	}
	return notes, nil
}

// restoreExportedFiles is the files adapter for a verified account archive.
// The archive's account, owners and share flags are never authority: Restore
// binds everything to destination and makes it private.
func restoreExportedFiles(destination string, archive *account.ImportArchive) (int, error) {
	items, err := readExportedFiles(archive)
	if err != nil {
		return 0, err
	}
	return internalfiles.Restore(destination, items)
}

func readExportedFiles(archive *account.ImportArchive) ([]internalfiles.ArchivedFile, error) {
	index, err := archive.Open("files/index.json")
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(io.LimitReader(index, 16<<20))
	decoder.DisallowUnknownFields()
	var metadata []internalfiles.File
	decodeErr := decoder.Decode(&metadata)
	if decodeErr == nil {
		if err := decoder.Decode(new(any)); err != io.EOF {
			decodeErr = fmt.Errorf("invalid trailing file index data")
		}
	}
	closeErr := index.Close()
	if decodeErr != nil {
		return nil, decodeErr
	}
	if closeErr != nil {
		return nil, closeErr
	}
	if len(metadata) > 100000 {
		return nil, fmt.Errorf("file index is too large")
	}
	seen := make(map[string]bool, len(metadata))
	stagedBytes := int64(0)
	for _, item := range metadata {
		if item.ID == "" || seen[item.ID] {
			return nil, fmt.Errorf("duplicate or empty file ID in archive")
		}
		seen[item.ID] = true
		if item.Size < 0 || item.Size > internalfiles.MaxBytes || int64(item.Size) > int64(internalfiles.MaxOwnerBytes)-stagedBytes {
			return nil, fmt.Errorf("archived files exceed the import staging limit")
		}
		stagedBytes += int64(item.Size)
	}
	items := make([]internalfiles.ArchivedFile, 0, len(metadata))
	for _, item := range metadata {
		name := path.Base(strings.TrimSpace(item.Name))
		name = strings.ReplaceAll(name, `\`, "-")
		entry, err := archive.Open("files/" + item.ID + "/" + name)
		if err != nil {
			return nil, fmt.Errorf("file %q is missing from archive: %w", item.ID, err)
		}
		content, readErr := io.ReadAll(io.LimitReader(entry, internalfiles.MaxBytes+1))
		closeErr := entry.Close()
		if readErr != nil {
			return nil, readErr
		}
		if closeErr != nil {
			return nil, closeErr
		}
		if len(content) > internalfiles.MaxBytes {
			return nil, fmt.Errorf("file %q exceeds the import limit", item.ID)
		}
		items = append(items, internalfiles.ArchivedFile{Metadata: item, Content: content})
	}
	return items, nil
}
