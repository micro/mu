package server

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"mu/account"
	"mu/internal/auth"
	internalfiles "mu/internal/files"
	internalnotes "mu/internal/notes"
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

	internalnotes.Add(source, "Moving note", "Only the destination should receive this.")
	if _, err := internalfiles.Put(source, "move.txt", "text/plain", "portable file", "text"); err != nil {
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
	if first.Code != http.StatusOK || !bytes.Contains(first.Body.Bytes(), []byte("Added 1 notes and 1 files")) {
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

	second := importOnce()
	if second.Code != http.StatusOK || !bytes.Contains(second.Body.Bytes(), []byte("Added 0 notes and 0 files")) {
		t.Fatalf("retry import = %d %s", second.Code, second.Body.String())
	}
	if len(internalfiles.List(destination)) != 1 {
		t.Fatal("retry duplicated restored files")
	}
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
