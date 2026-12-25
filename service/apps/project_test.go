package apps

import (
	"archive/zip"
	"bytes"
	"io"
	"mu/internal/auth"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestProjectOwnerExport(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a := deviceFixture(t)
	auth.SetAccountForTest(&auth.Account{ID: a.AuthorID, Approved: true})
	defer auth.RemoveAccountForTest(a.AuthorID)
	s, err := auth.CreateSession(a.AuthorID)
	if err != nil {
		t.Fatal(err)
	}
	defer auth.EndSession(s.Token)
	r := httptest.NewRequest("GET", "/apps/"+a.Slug+"/project.zip", nil)
	w := httptest.NewRecorder()
	Handler(w, r)
	if w.Code != 404 {
		t.Fatal("public app leaked project", w.Code)
	}
	r.AddCookie(&http.Cookie{Name: "session", Value: s.Token})
	w = httptest.NewRecorder()
	Handler(w, r)
	z, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	if err != nil {
		t.Fatal(err, w.Code)
	}
	if len(z.File) != 8 {
		t.Fatal("unexpected files", len(z.File))
	}
	f, err := z.Open("index.html")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	html, err := io.ReadAll(f)
	if err != nil || string(html) != a.HTML {
		t.Fatal("expected original HTML only", err)
	}
}
