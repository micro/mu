package site

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestChromeExtensionDownload(t *testing.T) {
	guide := httptest.NewRecorder()
	DevelopersHandler(guide, httptest.NewRequest("GET", "/developers", nil))
	page := guide.Body.String()
	if !strings.Contains(page, `id="extensions"`) || !strings.Contains(page, `href="/download/open-in-micro.zip"`) {
		t.Fatal("missing extension download")
	}
	w := httptest.NewRecorder()
	DownloadHandler(w, httptest.NewRequest("GET", "/download/open-in-micro.zip", nil))
	if w.Code != 200 || w.Header().Get("Content-Type") != "application/zip" {
		t.Fatal(w.Code, w.Header())
	}
	z, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	if err != nil || len(z.File) != 3 {
		t.Fatal("invalid archive", err)
	}
	for _, name := range []string{"manifest.json", "worker.js", "README.txt"} {
		f, err := z.Open(name)
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(f)
		f.Close()
		want, readErr := chromeFiles.ReadFile("extensions/chrome/" + name)
		if err != nil || readErr != nil || !bytes.Equal(data, want) {
			t.Fatal(name, err, readErr)
		}
	}
}
