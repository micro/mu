package server

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"mu/account"
	"mu/agent"
	"mu/internal/auth"
	"mu/internal/blob"
	internalcontacts "mu/internal/contacts"
	"mu/internal/data"
	internalfiles "mu/internal/files"
	internalnotes "mu/internal/notes"
	internalthread "mu/internal/thread"
	"mu/internal/userdb"
	"mu/service/apps"
	"mu/service/mail"
)

func TestAccountImportHandlerRestoresPrivateNotesAndFilesAndRetries(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const source, destination = "import_ui_source", "import_ui_destination"
	auth.SetAccountForTest(&auth.Account{ID: source, Name: "Source"})
	auth.SetAccountForTest(&auth.Account{ID: destination, Name: "Destination"})
	defer auth.RemoveAccountForTest(source)
	defer auth.RemoveAccountForTest(destination)
	defer internalnotes.Clear(source)
	defer internalnotes.Clear(destination)
	defer internalthread.Forget(source)
	defer internalthread.Forget(destination)
	defer mail.DeleteInbox(source)
	defer mail.DeleteInbox(destination)

	internalnotes.Add(source, "Moving note", "Only the destination should receive this.")
	if _, err := internalfiles.Put(source, "move.txt", "text/plain", "portable file", "text"); err != nil {
		t.Fatal(err)
	}
	sourceContact, err := internalcontacts.Add(source, "Sarah", "sarah@example.test", "+441234", "Supplier")
	if err != nil {
		t.Fatal(err)
	}
	sourceThread := internalthread.Open(source, "mail", "<portable-chain@example.test>")
	internalthread.Join(source, sourceThread.ID, internalthread.Party{Kind: internalthread.RolePerson, Key: "sarah@example.test", Name: "Sarah"})
	internalthread.Add(internalthread.Message{Account: source, Thread: sourceThread.ID, Role: internalthread.RolePerson, Text: "Can we speak Friday?", Ref: "<portable-message@example.test>", From: "sarah@example.test", To: "owner@example.test"})
	if err := mail.SendMessageTo(mail.Delivery{From: "Sarah", FromID: "sarah@example.test", ToID: source, Subject: "Portable mail", Body: "The contract is attached.", MessageID: "<portable-mail@example.test>", Tag: "supplier", SenderIP: "192.0.2.10", Attachment: &mail.Attachment{Name: "contract.txt", Type: "text/plain", Content: []byte("portable attachment")}}); err != nil {
		t.Fatal(err)
	}
	sourceMail := mail.FindMessageByMessageID("<portable-mail@example.test>")
	if sourceMail == nil {
		t.Fatal("source mail missing")
	}
	if err := mail.SendMessageTo(mail.Delivery{From: "Sarah", FromID: "sarah@example.test", ToID: source, Subject: "Re: Portable mail", Body: "One more detail.", ReplyTo: sourceMail.ID, MessageID: "<portable-mail-reply@example.test>"}); err != nil {
		t.Fatal(err)
	}
	sourceRecord, err := userdb.Create("apps/focus-queue", source, "items", map[string]any{"title": "Call supplier"}, true)
	if err != nil {
		t.Fatal(err)
	}
	workflowSteps := `[{"agent":"micro-text","instruction":"Extract priorities"}]`
	sourceWorkflow, err := userdb.Create("studio/workflows", source, "definitions", map[string]any{"name": "Personal brief", "description": "Prepare the day", "example": "Notes", "steps": workflowSteps, "ignored": "not portable"}, true)
	if err != nil {
		t.Fatal(err)
	}
	sourceAgent, err := userdb.Create("agents", source, "agents", map[string]any{
		"name": "Research", "kind": "hosted", "prompt": "Find evidence", "description": "Research assistant", "services": "",
		"token_id": "source-token", "profile_public": true, "website": "https://source.example", "tag": "research",
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := data.SaveJSON("apps/focus-queue/"+source+".json", map[string]any{"layout": "compact"}); err != nil {
		t.Fatal(err)
	}
	imageContent, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=")
	if err != nil {
		t.Fatal(err)
	}
	sourceImage, err := userdb.Create("images", source, "generated", map[string]any{"prompt": "Portable image"}, true)
	if err != nil {
		t.Fatal(err)
	}
	sourceImageKey := "images/gen/" + sourceImage.ID + ".png"
	if err := blob.Put(sourceImageKey, imageContent, "image/png"); err != nil {
		t.Fatal(err)
	}
	sourceImage.Data["file"] = sourceImageKey
	if _, err := userdb.Update("images", source, "generated", sourceImage.ID, sourceImage.Data, true); err != nil {
		t.Fatal(err)
	}

	sourceSession, err := auth.CreateSession(source)
	if err != nil {
		t.Fatal(err)
	}
	exportRequest := httptest.NewRequest(http.MethodPost, "/account/export", nil)
	exportRequest.AddCookie(&http.Cookie{Name: "session", Value: sourceSession.Token})
	exportRequest.Header.Set("X-CSRF-Token", auth.CSRFToken(exportRequest))
	exportResponse := httptest.NewRecorder()
	account.ExportHandler(accountExportSources()...)(exportResponse, exportRequest)
	if exportResponse.Code != http.StatusOK {
		t.Fatalf("export = %d %s", exportResponse.Code, exportResponse.Body.String())
	}
	archive := append([]byte(nil), exportResponse.Body.Bytes()...)

	destinationSession, err := auth.CreateSession(destination)
	if err != nil {
		t.Fatal(err)
	}
	importOnce := func() *httptest.ResponseRecorder {
		t.Helper()
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		if err := form.WriteField("confirm", "private"); err != nil {
			t.Fatal(err)
		}
		part, err := form.CreateFormFile("archive", "mu-export.zip")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(archive); err != nil {
			t.Fatal(err)
		}
		if err := form.Close(); err != nil {
			t.Fatal(err)
		}
		request := httptest.NewRequest(http.MethodPost, "/account/import", &body)
		request.Header.Set("Content-Type", form.FormDataContentType())
		request.AddCookie(&http.Cookie{Name: "session", Value: destinationSession.Token})
		request.Header.Set("X-CSRF-Token", auth.CSRFToken(request))
		response := httptest.NewRecorder()
		AccountImportHandler(response, request)
		return response
	}

	first := importOnce()
	if first.Code != http.StatusOK || !bytes.Contains(first.Body.Bytes(), []byte("Added 1 notes, 1 files, 1 images, 1 app records, 1 app data stores, 1 contacts, 1 conversations, 1 agents, 1 workflows and 2 mail messages")) {
		t.Fatalf("first import = %d %s", first.Code, first.Body.String())
	}
	if got := internalnotes.Get(destination, "Moving note"); got != "Only the destination should receive this." {
		t.Fatalf("restored note = %q", got)
	}
	files := internalfiles.List(destination)
	if len(files) != 1 || files[0].Owner != destination || files[0].Public {
		t.Fatalf("restored files = %+v", files)
	}
	_, content, err := internalfiles.Get(destination, files[0].ID)
	if err != nil || string(content) != "portable file" {
		t.Fatalf("restored file = %q, %v", content, err)
	}
	var restoredRecords []userdb.Record
	if err := userdb.ExportOwnerEach(destination, func(collection userdb.ExportCollection) error {
		if collection.Namespace == "apps/focus-queue" && collection.Collection == "items" {
			restoredRecords = append(restoredRecords, collection.Records...)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(restoredRecords) != 1 || restoredRecords[0].ID == sourceRecord.ID || restoredRecords[0].Owner != destination || restoredRecords[0].Public || restoredRecords[0].Data["title"] != "Call supplier" {
		t.Fatalf("restored app records = %+v", restoredRecords)
	}
	storeSeen := false
	if got := apps.ExportStores(destination, func(slug string, store map[string]interface{}) error {
		storeSeen = true
		if slug != "focus-queue" || store["layout"] != "compact" {
			t.Fatalf("restored app store = %s %#v", slug, store)
		}
		return nil
	}); got != nil {
		t.Fatal(got)
	}
	if !storeSeen {
		t.Fatal("restored app store missing")
	}
	restoredImages, err := userdb.List("images", destination, "generated", "mine", nil, "", "", 10)
	if err != nil || len(restoredImages) != 1 {
		t.Fatalf("restored images = %+v, %v", restoredImages, err)
	}
	restoredImage := restoredImages[0]
	restoredKey, _ := restoredImage.Data["file"].(string)
	if restoredImage.ID == sourceImage.ID || restoredImage.Owner != destination || restoredImage.Public || restoredKey != "images/gen/"+restoredImage.ID+".png" {
		t.Fatalf("restored image record = %+v", restoredImage)
	}
	if restoredContent, err := blob.Get(restoredKey); err != nil || !bytes.Equal(restoredContent, imageContent) {
		t.Fatalf("restored image bytes = %x, %v", restoredContent, err)
	}
	restoredContacts := internalcontacts.List(destination)
	if len(restoredContacts) != 1 || restoredContacts[0].ID == sourceContact.ID || restoredContacts[0].Owner != destination || restoredContacts[0].Email != "sarah@example.test" {
		t.Fatalf("restored contacts = %+v", restoredContacts)
	}
	restoredThreads := internalthread.Export(destination)
	if len(restoredThreads) != 1 || restoredThreads[0].Thread.ID == sourceThread.ID || restoredThreads[0].Thread.Account != destination || len(restoredThreads[0].Thread.Parties) != 1 || len(restoredThreads[0].Messages) != 1 {
		t.Fatalf("restored conversations = %+v", restoredThreads)
	}
	if message := restoredThreads[0].Messages[0]; message.Account != destination || message.Thread != restoredThreads[0].Thread.ID || message.Ref != "<portable-message@example.test>" || message.From != "sarah@example.test" {
		t.Fatalf("restored message = %+v", message)
	}
	restoredWorkflows, err := userdb.List("studio/workflows", destination, "definitions", "own", nil, "", "", 10)
	if err != nil || len(restoredWorkflows) != 1 {
		t.Fatalf("restored workflows = %+v, %v", restoredWorkflows, err)
	}
	if workflow := restoredWorkflows[0]; workflow.ID == sourceWorkflow.ID || workflow.Owner != destination || workflow.Public || workflow.Data["name"] != "Personal brief" || workflow.Data["steps"] != workflowSteps || workflow.Data["ignored"] != nil {
		t.Fatalf("restored workflow = %+v", workflow)
	}
	restoredAgents := agent.Agents(destination)
	if len(restoredAgents) != 1 || restoredAgents[0].ID == sourceAgent.ID || !restoredAgents[0].PendingReview || restoredAgents[0].Name != "Research" || restoredAgents[0].TokenID != "" || restoredAgents[0].ProfilePublic || restoredAgents[0].Website != "" || restoredAgents[0].Tag != "" {
		t.Fatalf("restored agents = %+v", restoredAgents)
	}
	if _, err := agent.AskAs(destination, restoredAgents[0].ID); err == nil {
		t.Fatal("restored agent ran before scope review")
	}
	restoredMail := mail.ExportMessages(destination)
	var restoredRoot, restoredReply *mail.Message
	for _, message := range restoredMail {
		switch message.Body {
		case "The contract is attached.":
			restoredRoot = message
		case "One more detail.":
			restoredReply = message
		}
	}
	if len(restoredMail) != 2 || restoredRoot == nil || restoredReply == nil || restoredRoot.ID == sourceMail.ID || restoredRoot.ToID != destination || restoredReply.ToID != destination || restoredRoot.ThreadID != restoredReply.ThreadID {
		t.Fatalf("restored mail = %+v", restoredMail)
	}
	if restoredRoot.Tag != "" || restoredRoot.SenderIP != "" || restoredRoot.Arrival != nil || !strings.HasSuffix(restoredRoot.MessageID, "@import.invalid>") {
		t.Fatalf("restored mail retained live authority = %+v", restoredRoot)
	}
	attachment, err := base64.StdEncoding.DecodeString(restoredRoot.Attachment)
	if err != nil || string(attachment) != "portable attachment" || restoredRoot.AttachmentName != "contract.txt" {
		t.Fatalf("restored attachment = %q, %v", attachment, err)
	}
	if err := userdb.Delete("images", source, "generated", sourceImage.ID); err != nil {
		t.Fatal(err)
	}
	if err := internalcontacts.Remove(source, sourceContact.ID); err != nil {
		t.Fatal(err)
	}
	internalthread.Delete(source, sourceThread.ID)
	if err := userdb.Delete("studio/workflows", source, "definitions", sourceWorkflow.ID); err != nil {
		t.Fatal(err)
	}
	if err := userdb.Delete("agents", source, "agents", sourceAgent.ID); err != nil {
		t.Fatal(err)
	}
	mail.DeleteInbox(source)

	second := importOnce()
	if second.Code != http.StatusOK || !bytes.Contains(second.Body.Bytes(), []byte("Added 0 notes, 0 files, 0 images, 0 app records, 0 app data stores, 0 contacts, 0 conversations, 0 agents, 0 workflows and 0 mail messages")) {
		t.Fatalf("retry import = %d %s", second.Code, second.Body.String())
	}
	if len(internalfiles.List(destination)) != 1 {
		t.Fatal("retry duplicated restored files")
	}
	retriedImages, err := userdb.List("images", destination, "generated", "mine", nil, "", "", 10)
	if err != nil || len(retriedImages) != 1 || retriedImages[0].ID != restoredImage.ID {
		t.Fatalf("retry duplicated or remapped image: %+v, %v", retriedImages, err)
	}
	if contacts := internalcontacts.List(destination); len(contacts) != 1 || contacts[0].ID != restoredContacts[0].ID {
		t.Fatalf("retry duplicated or remapped contacts: %+v", contacts)
	}
	if conversations := internalthread.Export(destination); len(conversations) != 1 || conversations[0].Thread.ID != restoredThreads[0].Thread.ID {
		t.Fatalf("retry duplicated or remapped conversations: %+v", conversations)
	}
	if workflows, err := userdb.List("studio/workflows", destination, "definitions", "own", nil, "", "", 10); err != nil || len(workflows) != 1 || workflows[0].ID != restoredWorkflows[0].ID {
		t.Fatalf("retry duplicated or remapped workflows: %+v, %v", workflows, err)
	}
	if agents := agent.Agents(destination); len(agents) != 1 || agents[0].ID != restoredAgents[0].ID {
		t.Fatalf("retry duplicated or remapped agents: %+v", agents)
	}
	if retriedMail := mail.ExportMessages(destination); len(retriedMail) != 2 || !sameMailIDs(retriedMail, restoredMail) {
		t.Fatalf("retry duplicated or remapped mail: %+v", retriedMail)
	}
}

func sameMailIDs(left, right []*mail.Message) bool {
	ids := make(map[string]bool, len(left))
	for _, message := range left {
		ids[message.ID] = true
	}
	for _, message := range right {
		if !ids[message.ID] {
			return false
		}
	}
	return len(left) == len(right)
}

func TestAccountImportHandlerRequiresConfirmationAndVerifiedArchive(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "import_ui_invalid"
	auth.SetAccountForTest(&auth.Account{ID: owner, Name: "Owner"})
	defer auth.RemoveAccountForTest(owner)
	session, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}

	request := accountImportRequest(t, session.Token, "", []byte("not a zip"))
	response := httptest.NewRecorder()
	AccountImportHandler(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("missing confirmation = %d %s", response.Code, response.Body.String())
	}

	request = accountImportRequest(t, session.Token, "private", []byte("not a zip"))
	response = httptest.NewRecorder()
	AccountImportHandler(response, request)
	if response.Code != http.StatusBadRequest || !bytes.Contains(response.Body.Bytes(), []byte("failed its manifest")) {
		t.Fatalf("invalid archive = %d %s", response.Code, response.Body.String())
	}
}

func TestReadExportedAppStoresAcceptsIndentedMuExportBeyondCompactLimit(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "import_indented_store"
	auth.SetAccountForTest(&auth.Account{ID: owner, Name: "Owner"})
	defer auth.RemoveAccountForTest(owner)
	session, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	values := make([]int, 32000)
	store := make(map[string]interface{}, 40)
	for i := 0; i < 40; i++ {
		store[fmt.Sprintf("key-%02d", i)] = values
	}
	source := func(_ string, emit func(account.ExportFile) error) error {
		return emit(account.ExportJSONFile("workspace/app-storage/large-store.json", store))
	}
	request := httptest.NewRequest(http.MethodPost, "/account/export", nil)
	request.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
	request.Header.Set("X-CSRF-Token", auth.CSRFToken(request))
	response := httptest.NewRecorder()
	account.ExportHandler(source)(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("export = %d %s", response.Code, response.Body.String())
	}
	zr, err := zip.NewReader(bytes.NewReader(response.Body.Bytes()), int64(response.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	var exportedSize uint64
	for _, file := range zr.File {
		if file.Name == "workspace/app-storage/large-store.json" {
			exportedSize = file.UncompressedSize64
		}
	}
	oldCompactLimit := uint64(apps.MaxStoreKeys * (apps.MaxStoreValueSize + 1024))
	if exportedSize <= oldCompactLimit {
		t.Fatalf("fixture does not exercise indented export expansion: %d <= %d", exportedSize, oldCompactLimit)
	}
	checked, err := account.VerifyImportArchive(bytes.NewReader(response.Body.Bytes()), int64(response.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	stores, err := readExportedAppStores(checked)
	if err != nil {
		t.Fatal(err)
	}
	if len(stores) != 1 || stores[0].Slug != "large-store" || len(stores[0].Data) != 40 {
		t.Fatalf("stores = %+v", stores)
	}
}

func accountImportRequest(t *testing.T, sessionToken, confirmation string, archive []byte) *http.Request {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	if confirmation != "" {
		if err := form.WriteField("confirm", confirmation); err != nil {
			t.Fatal(err)
		}
	}
	part, err := form.CreateFormFile("archive", "mu-export.zip")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(archive); err != nil {
		t.Fatal(err)
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/account/import", &body)
	request.Header.Set("Content-Type", form.FormDataContentType())
	request.AddCookie(&http.Cookie{Name: "session", Value: sessionToken})
	request.Header.Set("X-CSRF-Token", auth.CSRFToken(request))
	return request
}
