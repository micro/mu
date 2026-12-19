package server

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"mu/internal/auth"
)

type countingReadCloser struct {
	reader io.Reader
	read   int
}

func (r *countingReadCloser) Read(p []byte) (int, error) {
	n, err := r.reader.Read(p)
	r.read += n
	return n, err
}

func (*countingReadCloser) Close() error { return nil }

func TestAccountImportIsBoundedBeforeBrowserCSRFParsing(t *testing.T) {
	const owner = "bounded_import_owner"
	auth.SetAccountForTest(&auth.Account{ID: owner, Name: "Owner"})
	defer auth.RemoveAccountForTest(owner)
	session, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}

	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	requestForToken := httptest.NewRequest(http.MethodPost, "/account/import", nil)
	requestForToken.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
	if err := form.WriteField("_csrf", auth.CSRFToken(requestForToken)); err != nil {
		t.Fatal(err)
	}
	part, err := form.CreateFormFile("archive", "oversized.zip")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(bytes.Repeat([]byte("x"), 4096)); err != nil {
		t.Fatal(err)
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}

	for _, route := range []string{"/account/import", "/account/import/", "/account//import///", "/account/data/../import"} {
		t.Run(route, func(t *testing.T) {
			reader := &countingReadCloser{reader: bytes.NewReader(body.Bytes())}
			request := httptest.NewRequest(http.MethodPost, route, nil)
			request.Body = reader
			request.ContentLength = -1 // exercise a chunked/unknown-length request
			request.Header.Set("Content-Type", form.FormDataContentType())
			request.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
			response := httptest.NewRecorder()
			if boundedBrowserWriteAllowedAt(response, request, 1024) {
				t.Fatal("oversized multipart request passed the browser write gate")
			}
			if reader.read > 1025 { // MaxBytesReader reads at most limit+1 to detect overflow.
				t.Fatalf("browser write gate consumed %d bytes before enforcing the limit", reader.read)
			}
		})
	}
}

func TestAccountImportRejectsDeclaredOversizeBeforeReading(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost, "/account/import", bytes.NewReader([]byte("unused")))
	reader := &countingReadCloser{reader: request.Body}
	request.Body = reader
	request.ContentLength = 1025
	if boundedBrowserWriteAllowedAt(httptest.NewRecorder(), request, 1024) {
		t.Fatal("declared oversized request passed")
	}
	if reader.read != 0 {
		t.Fatalf("read %d bytes from a declared oversized request", reader.read)
	}
}
