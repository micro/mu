package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestAppProject(t *testing.T) {
	t.Chdir(t.TempDir())
	init := []string{"init", "weekly-list"}
	if err := appProject(init, nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	if appProject(init, nil, io.Discard) == nil || appProject([]string{"init", "../escape"}, nil, io.Discard) == nil {
		t.Fatal("unsafe init")
	}
	t.Chdir("weekly-list")
	preview := previewApp("index.html", "localhost")
	for _, path := range []string{"/", "/.env", "/index.html"} {
		w := httptest.NewRecorder()
		preview.ServeHTTP(w, httptest.NewRequest("GET", "http://localhost"+path, nil))
		if path == "/" {
			if w.Code != 200 || !strings.Contains(w.Body.String(), "weekly list") || !strings.Contains(w.Header().Get("Content-Security-Policy"), "sandbox allow-scripts allow-forms; form-action 'none'") {
				t.Fatal(w)
			}
		} else if w.Code != 404 {
			t.Fatal(path, w.Code)
		}
	}
	if err := os.Symlink("index.html", "linked.html"); err == nil {
		if _, err := readArtifact("linked.html"); err == nil {
			t.Fatal("preview followed a symlink")
		}
	}
	if appCommand([]string{"list"}) || appCommand([]string{"read", "foo"}) {
		t.Fatal("reserved existing service command")
	}
}

func TestAppDeploy(t *testing.T) {
	t.Chdir(t.TempDir())
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var m map[string]any
		if err := json.NewDecoder(r.Body).Decode(&m); err != nil {
			t.Error(err)
		}
		if r.Method != "POST" || r.Header.Get("Authorization") != "Bearer test" {
			t.Error("expected authenticated POST")
		}
		switch r.URL.Path {
		case "/api/v1/apps/create":
			if m["private"] != true || m["slug"] != "weekly-list" || m["html"] != "<p>First</p>" {
				t.Error(m)
			}
		case "/api/v1/apps/edit":
			if len(m) != 2 || m["slug"] != "weekly-list-2" || m["html"] != "<p>Next</p>" {
				t.Error(m)
			}
		default:
			t.Error(r.URL.Path)
		}
		io.WriteString(w, `{"result":"ok","data":{"item":{"kind":"app","id":"weekly-list-2"}}}`)
	}))
	defer srv.Close()
	c := NewClient(&ResolvedConfig{URL: srv.URL, Token: "test"})
	for _, tc := range []struct{ mode, slug, body string }{{"--new", "weekly-list", "<p>First</p>"}, {"--update", "weekly-list-2", "<p>Next</p>"}} {
		if err := os.WriteFile("dist.html", []byte(tc.body), 0600); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		if err := appProject([]string{"deploy", tc.mode, tc.slug, "dist.html"}, c, &out); err != nil || out.String() != srv.URL+"/apps/weekly-list-2\n" {
			t.Fatal(out.String(), err)
		}
	}
	if err := os.WriteFile("index.html", make([]byte, 262145), 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"deploy", "weekly-list"}, {"deploy", "--new", "weekly-list"}, {"deploy", "--update", "bad slug", "dist.html"}} {
		if appProject(args, c, io.Discard) == nil {
			t.Fatal(args)
		}
	}
	if calls != 2 {
		t.Fatal(calls)
	}
	for _, raw := range []string{"http://example.org", "https://user@host", "https://example.org/path"} {
		if appOrigin(raw) {
			t.Fatal(raw)
		}
	}
}
