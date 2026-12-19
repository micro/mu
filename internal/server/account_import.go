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
	"mu/agent"
	"mu/internal/app"
	"mu/internal/auth"
	internalcontacts "mu/internal/contacts"
	internalfiles "mu/internal/files"
	internalnotes "mu/internal/notes"
	internalthread "mu/internal/thread"
	"mu/internal/userdb"
	"mu/service/apps"
	"mu/service/images"
	"mu/service/mail"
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
		app.BadRequest(w, r, "Confirm that supported workspace data should become private data in this account.")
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
	appRecords, err := readExportedAppRecords(acc.ID, checked)
	if err != nil {
		app.BadRequest(w, r, "The exported app records are invalid: "+err.Error())
		return
	}
	appStores, err := readExportedAppStores(checked)
	if err != nil {
		app.BadRequest(w, r, "The exported app data is invalid: "+err.Error())
		return
	}
	imagePlan, err := readExportedImages(acc.ID, checked)
	if err != nil {
		app.BadRequest(w, r, "The exported images are invalid: "+err.Error())
		return
	}
	contactRecords, err := readExportedContacts(acc.ID, checked)
	if err != nil {
		app.BadRequest(w, r, "The exported contacts are invalid: "+err.Error())
		return
	}
	conversationPlan, err := readExportedConversations(acc.ID, checked)
	if err != nil {
		app.BadRequest(w, r, "The exported conversations are invalid: "+err.Error())
		return
	}
	agentRecords, err := readExportedAgents(acc.ID, checked)
	if err != nil {
		app.BadRequest(w, r, "The exported agents are invalid: "+err.Error())
		return
	}
	workflowRecords, err := readExportedWorkflows(acc.ID, checked)
	if err != nil {
		app.BadRequest(w, r, "The exported workflows are invalid: "+err.Error())
		return
	}
	mailPlan, err := readExportedMail(checked.SourceAccount(), acc.ID, checked)
	if err != nil {
		app.BadRequest(w, r, "The exported mail is invalid: "+err.Error())
		return
	}
	if err := internalnotes.ValidateRestore(acc.ID, notes); err != nil {
		app.Error(w, r, http.StatusConflict, "Notes could not be imported: "+err.Error()+" Nothing was changed.")
		return
	}
	for _, collection := range appRecords {
		if err := userdb.ValidateRestorePrivate(collection.Namespace, acc.ID, collection.Collection, collection.Records); err != nil {
			app.Error(w, r, http.StatusConflict, "App data could not be imported: "+err.Error()+" Nothing was changed.")
			return
		}
	}
	if err := apps.ValidateStoreRestore(acc.ID, appStores); err != nil {
		app.Error(w, r, http.StatusConflict, "App data could not be imported: "+err.Error()+" Nothing was changed.")
		return
	}
	if err := internalcontacts.ValidatePrivateRestore(acc.ID, contactRecords); err != nil {
		app.Error(w, r, http.StatusConflict, "Contacts could not be imported: "+err.Error()+" Nothing was changed.")
		return
	}
	if err := internalthread.ValidatePrivateRestore(conversationPlan); err != nil {
		app.Error(w, r, http.StatusConflict, "Conversations could not be imported: "+err.Error()+" Nothing was changed.")
		return
	}
	if err := agent.ValidatePrivateAgentRestore(acc.ID, agentRecords); err != nil {
		app.Error(w, r, http.StatusConflict, "Agents could not be imported: "+err.Error()+" Nothing was changed.")
		return
	}
	if err := agent.ValidatePrivateWorkflowRestore(acc.ID, workflowRecords); err != nil {
		app.Error(w, r, http.StatusConflict, "Workflows could not be imported: "+err.Error()+" Nothing was changed.")
		return
	}
	if err := mail.ValidatePrivateRestore(mailPlan); err != nil {
		app.Error(w, r, http.StatusConflict, "Mail could not be imported: "+err.Error()+" Nothing was changed.")
		return
	}

	fileCount, err := internalfiles.Restore(acc.ID, files)
	if err != nil {
		app.Error(w, r, http.StatusConflict, "Files could not be imported: "+err.Error()+" Nothing was overwritten; matching imports are safe to retry.")
		return
	}
	imageCount, err := images.RestorePrivate(imagePlan)
	if err != nil {
		app.Error(w, r, http.StatusConflict, "Images could not be imported: "+err.Error()+" Files already imported are private and a retry will skip them.")
		return
	}
	noteCount, err := internalnotes.Restore(acc.ID, notes)
	if err != nil {
		app.Error(w, r, http.StatusConflict, "Notes could not be imported: "+err.Error()+" Files already imported are private and a retry will skip them.")
		return
	}
	appRecordCount := 0
	for _, collection := range appRecords {
		added, restoreErr := userdb.RestorePrivate(collection.Namespace, acc.ID, collection.Collection, collection.Records)
		if restoreErr != nil {
			app.Error(w, r, http.StatusConflict, "App records could not be imported: "+restoreErr.Error()+" Notes, files and any earlier app records are private; a retry will skip matching items.")
			return
		}
		appRecordCount += added
	}
	appStoreCount, err := apps.RestoreStores(acc.ID, appStores)
	if err != nil {
		app.Error(w, r, http.StatusConflict, "App data could not be imported: "+err.Error()+" Notes, files and app records already imported are private; a retry will skip matching items.")
		return
	}
	contactCount, err := internalcontacts.RestorePrivate(acc.ID, contactRecords)
	if err != nil {
		app.Error(w, r, http.StatusConflict, "Contacts could not be imported: "+err.Error()+" Earlier imported data is private and a retry will skip matching items.")
		return
	}
	conversationCount, err := internalthread.RestorePrivate(conversationPlan)
	if err != nil {
		app.Error(w, r, http.StatusConflict, "Conversations could not be imported: "+err.Error()+" Earlier imported data is private and a retry will skip matching items.")
		return
	}
	agentCount, err := agent.RestorePrivateAgents(acc.ID, agentRecords)
	if err != nil {
		app.Error(w, r, http.StatusConflict, "Agents could not be imported: "+err.Error()+" Earlier imported data is private and a retry will skip matching items.")
		return
	}
	workflowCount, err := agent.RestorePrivateWorkflows(acc.ID, workflowRecords)
	if err != nil {
		app.Error(w, r, http.StatusConflict, "Workflows could not be imported: "+err.Error()+" Earlier imported data is private and a retry will skip matching items.")
		return
	}
	mailCount, err := mail.RestorePrivate(mailPlan)
	if err != nil {
		app.Error(w, r, http.StatusConflict, "Mail could not be imported: "+err.Error()+" Earlier imported data is private and a retry will skip matching items.")
		return
	}

	reviewAgents := ""
	if agentCount > 0 {
		reviewAgents = `<a href="/studio?view=agents">Review restored agents</a>`
	}
	body := fmt.Sprintf(`<div class="page-stack"><p role="status"><strong>Import complete.</strong></p><p>Added %d notes, %d files, %d images, %d app records, %d app data stores, %d contacts, %d conversations, %d agents, %d workflows and %d mail messages to this account. Existing matching items were left unchanged.</p><p>Imported items are private. Restored agents retain their name, description, instruction and currently available service choices, but remain dormant until reviewed and saved in Studio; credentials, payments, publishing, app settings, model choice and mail addresses are not restored. Mail retains its content, attachments and read state as history, but cannot carry delivery authentication, agent tags or provider connections into this account. Conversations retain their transcript, addresses and participants, but do not restore live agent, workflow, attachment or provider connections. Workflow definitions retain their steps, but do not restore schedules, run history or grants. App definitions must be installed separately. Account identity, credentials, connections, sharing, schedules and payment records were not imported.</p><div class="form-actions"><a class="btn" href="/account#data">Back to Account</a>%s<a href="/home?view=library">Open Library</a></div></div>`, noteCount, fileCount, imageCount, appRecordCount, appStoreCount, contactCount, conversationCount, agentCount, workflowCount, mailCount, reviewAgents)
	app.Respond(w, r, app.Response{Title: "Import complete", Description: "Mu account data import", HTML: app.EditorPage("/account#data", "Account", body)})
}

func readExportedAgents(destination string, archive *account.ImportArchive) ([]userdb.Record, error) {
	const archivePath = "workspace/records/agents/agents.json"
	present := false
	for _, name := range archive.Paths() {
		if name == archivePath {
			present = true
			break
		}
	}
	if !present {
		return agent.PreparePrivateAgentRestore(destination, userdb.ExportCollection{Namespace: "agents", Collection: "agents"})
	}
	entry, err := archive.Open(archivePath)
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(entry)
	decoder.DisallowUnknownFields()
	var exported userdb.ExportCollection
	decodeErr := decoder.Decode(&exported)
	if decodeErr == nil {
		if err := decoder.Decode(new(any)); err != io.EOF {
			decodeErr = fmt.Errorf("invalid trailing agent data")
		}
	}
	closeErr := entry.Close()
	if decodeErr != nil {
		return nil, decodeErr
	}
	if closeErr != nil {
		return nil, closeErr
	}
	return agent.PreparePrivateAgentRestore(destination, exported)
}

func readExportedMail(source, destination string, archive *account.ImportArchive) (*mail.PrivateRestorePlan, error) {
	const archivePath = "workspace/mail.json"
	present := false
	for _, name := range archive.Paths() {
		if name == archivePath {
			present = true
			break
		}
	}
	if !present {
		return mail.PreparePrivateRestore(source, destination, nil)
	}
	entry, err := archive.Open(archivePath)
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(entry)
	decoder.DisallowUnknownFields()
	var exported []*mail.Message
	decodeErr := decoder.Decode(&exported)
	if decodeErr == nil {
		if err := decoder.Decode(new(any)); err != io.EOF {
			decodeErr = fmt.Errorf("invalid trailing mail data")
		}
	}
	closeErr := entry.Close()
	if decodeErr != nil {
		return nil, decodeErr
	}
	if closeErr != nil {
		return nil, closeErr
	}
	return mail.PreparePrivateRestore(source, destination, exported)
}

func readExportedWorkflows(destination string, archive *account.ImportArchive) ([]userdb.Record, error) {
	const archivePath = "workspace/records/studio/workflows/definitions.json"
	present := false
	for _, name := range archive.Paths() {
		if name == archivePath {
			present = true
			break
		}
	}
	if !present {
		return agent.PreparePrivateWorkflowRestore(destination, userdb.ExportCollection{Namespace: "studio/workflows", Collection: "definitions"})
	}
	entry, err := archive.Open(archivePath)
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(entry)
	decoder.DisallowUnknownFields()
	var exported userdb.ExportCollection
	decodeErr := decoder.Decode(&exported)
	if decodeErr == nil {
		if err := decoder.Decode(new(any)); err != io.EOF {
			decodeErr = fmt.Errorf("invalid trailing workflow data")
		}
	}
	closeErr := entry.Close()
	if decodeErr != nil {
		return nil, decodeErr
	}
	if closeErr != nil {
		return nil, closeErr
	}
	return agent.PreparePrivateWorkflowRestore(destination, exported)
}

func readExportedContacts(destination string, archive *account.ImportArchive) ([]userdb.Record, error) {
	const archivePath = "workspace/records/contacts/contacts.json"
	present := false
	for _, name := range archive.Paths() {
		if name == archivePath {
			present = true
			break
		}
	}
	if !present {
		return internalcontacts.PreparePrivateRestore(destination, userdb.ExportCollection{Namespace: "contacts", Collection: "contacts"})
	}
	entry, err := archive.Open(archivePath)
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(entry)
	decoder.DisallowUnknownFields()
	var exported userdb.ExportCollection
	decodeErr := decoder.Decode(&exported)
	if decodeErr == nil {
		if err := decoder.Decode(new(any)); err != io.EOF {
			decodeErr = fmt.Errorf("invalid trailing contact data")
		}
	}
	closeErr := entry.Close()
	if decodeErr != nil {
		return nil, decodeErr
	}
	if closeErr != nil {
		return nil, closeErr
	}
	return internalcontacts.PreparePrivateRestore(destination, exported)
}

func readExportedConversations(destination string, archive *account.ImportArchive) (*internalthread.PrivateRestorePlan, error) {
	const archivePath = "workspace/conversations.json"
	present := false
	for _, name := range archive.Paths() {
		if name == archivePath {
			present = true
			break
		}
	}
	if !present {
		return internalthread.PreparePrivateRestore(destination, nil)
	}
	entry, err := archive.Open(archivePath)
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(entry)
	decoder.DisallowUnknownFields()
	var exported []internalthread.ExportThread
	decodeErr := decoder.Decode(&exported)
	if decodeErr == nil {
		if err := decoder.Decode(new(any)); err != io.EOF {
			decodeErr = fmt.Errorf("invalid trailing conversation data")
		}
	}
	closeErr := entry.Close()
	if decodeErr != nil {
		return nil, decodeErr
	}
	if closeErr != nil {
		return nil, closeErr
	}
	return internalthread.PreparePrivateRestore(destination, exported)
}

func readExportedImages(destination string, archive *account.ImportArchive) (*images.PrivateRestorePlan, error) {
	const recordPath = "workspace/records/images/generated.json"
	present := false
	imagePaths := make(map[string]string)
	for _, archivePath := range archive.Paths() {
		if archivePath == recordPath {
			present = true
		}
		if !strings.HasPrefix(archivePath, "images/") {
			continue
		}
		name := strings.TrimPrefix(archivePath, "images/")
		ext := strings.ToLower(path.Ext(name))
		id := strings.TrimSuffix(name, path.Ext(name))
		if id == "" || strings.Contains(id, "/") || (ext != ".png" && ext != ".jpg" && ext != ".jpeg" && ext != ".gif" && ext != ".webp") {
			return nil, fmt.Errorf("invalid image path %q", archivePath)
		}
		if imagePaths[id] != "" {
			return nil, fmt.Errorf("duplicate image bytes for %q", id)
		}
		imagePaths[id] = archivePath
	}
	if !present {
		if len(imagePaths) != 0 {
			return nil, fmt.Errorf("image bytes have no generated-image records")
		}
		return images.PreparePrivateRestore(destination, nil)
	}
	entry, err := archive.Open(recordPath)
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(entry)
	decoder.DisallowUnknownFields()
	var exported userdb.ExportCollection
	decodeErr := decoder.Decode(&exported)
	if decodeErr == nil {
		if err := decoder.Decode(new(any)); err != io.EOF {
			decodeErr = fmt.Errorf("invalid trailing image record data")
		}
	}
	closeErr := entry.Close()
	if decodeErr != nil {
		return nil, decodeErr
	}
	if closeErr != nil {
		return nil, closeErr
	}
	if exported.Namespace != "images" || exported.Collection != "generated" || len(exported.Records) > userdb.MaxRecords {
		return nil, fmt.Errorf("generated-image collection does not match its archive path")
	}
	archived := make([]images.ArchivedImage, 0, len(exported.Records))
	for _, record := range exported.Records {
		archivePath := imagePaths[record.ID]
		if archivePath == "" {
			// Older records can contain only an expired provider URL. Do not
			// restore metadata that cannot render independently.
			continue
		}
		delete(imagePaths, record.ID)
		imageEntry, err := archive.Open(archivePath)
		if err != nil {
			return nil, err
		}
		content, readErr := io.ReadAll(io.LimitReader(imageEntry, (12<<20)+1))
		closeErr := imageEntry.Close()
		if readErr != nil {
			return nil, readErr
		}
		if closeErr != nil {
			return nil, closeErr
		}
		if len(content) > 12<<20 {
			return nil, fmt.Errorf("image %q exceeds the restore limit", record.ID)
		}
		archived = append(archived, images.ArchivedImage{Record: record, Content: content})
	}
	if len(imagePaths) != 0 {
		return nil, fmt.Errorf("image bytes have no matching generated-image record")
	}
	return images.PreparePrivateRestore(destination, archived)
}

func readExportedAppRecords(destination string, archive *account.ImportArchive) ([]userdb.ExportCollection, error) {
	const prefix = "workspace/records/apps/"
	var collections []userdb.ExportCollection
	seen := map[string]bool{}
	for _, archivePath := range archive.Paths() {
		if !strings.HasPrefix(archivePath, prefix) || !strings.HasSuffix(archivePath, ".json") {
			continue
		}
		relative := strings.TrimSuffix(strings.TrimPrefix(archivePath, prefix), ".json")
		parts := strings.Split(relative, "/")
		if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
			return nil, fmt.Errorf("invalid app record path %q", archivePath)
		}
		namespace, collectionName := "apps/"+parts[0], parts[1]
		key := namespace + "\x00" + collectionName
		if seen[key] {
			return nil, fmt.Errorf("duplicate app collection %q", relative)
		}
		seen[key] = true
		entry, err := archive.Open(archivePath)
		if err != nil {
			return nil, err
		}
		// The ZIP entry has already been bounded and hashed in full. Decode to
		// its verified EOF, then apply compact per-record limits in userdb; Mu's
		// indented export can legitimately be larger than those compact bytes.
		decoder := json.NewDecoder(entry)
		decoder.DisallowUnknownFields()
		var exported userdb.ExportCollection
		decodeErr := decoder.Decode(&exported)
		if decodeErr == nil {
			if err := decoder.Decode(new(any)); err != io.EOF {
				decodeErr = fmt.Errorf("invalid trailing app record data")
			}
		}
		closeErr := entry.Close()
		if decodeErr != nil {
			return nil, decodeErr
		}
		if closeErr != nil {
			return nil, closeErr
		}
		if exported.Namespace != namespace || exported.Collection != collectionName || len(exported.Records) > userdb.MaxRecords {
			return nil, fmt.Errorf("app collection does not match %q", archivePath)
		}
		exported.Records, err = userdb.RemapPrivateRecordIDs(namespace, destination, collectionName, exported.Records)
		if err != nil {
			return nil, err
		}
		collections = append(collections, exported)
	}
	return collections, nil
}

func readExportedAppStores(archive *account.ImportArchive) ([]apps.ArchivedStore, error) {
	const prefix = "workspace/app-storage/"
	var stores []apps.ArchivedStore
	for _, archivePath := range archive.Paths() {
		if !strings.HasPrefix(archivePath, prefix) || !strings.HasSuffix(archivePath, ".json") {
			continue
		}
		slug := strings.TrimSuffix(strings.TrimPrefix(archivePath, prefix), ".json")
		if slug == "" || strings.Contains(slug, "/") {
			return nil, fmt.Errorf("invalid app data path %q", archivePath)
		}
		entry, err := archive.Open(archivePath)
		if err != nil {
			return nil, err
		}
		// VerifyImportArchive already checked this entry's exact uncompressed
		// size, checksum and the archive-wide workspace budget. Decode to that
		// verified EOF: Mu exports indented JSON, which can be substantially
		// larger than the compact SDK value quotas enforced by RestoreStores.
		decoder := json.NewDecoder(entry)
		var store map[string]interface{}
		decodeErr := decoder.Decode(&store)
		if decodeErr == nil {
			if err := decoder.Decode(new(any)); err != io.EOF {
				decodeErr = fmt.Errorf("invalid trailing app data")
			}
		}
		closeErr := entry.Close()
		if decodeErr != nil {
			return nil, decodeErr
		}
		if closeErr != nil {
			return nil, closeErr
		}
		stores = append(stores, apps.ArchivedStore{Slug: slug, Data: store})
	}
	return stores, nil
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
