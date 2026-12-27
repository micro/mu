package code

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"mu/internal/auth"
	"mu/service/shell"
)

func TestGitPage(t *testing.T) {
	if Spec.Page != "/code" || Spec.Icon == shell.Spec.Icon || shell.Spec.Page != "/shell" {
		t.Fatal("Code and Shell must have distinct pages and icons")
	}
	body := workspace("token", "mu", gitResult(GitRequest{Project: "mu", Action: "diff"}, GitResponse{Output: "<script>alert(1)</script>"}), "")
	for _, s := range []string{`method="post" action="/code"`, `name="_csrf"`, `value="mu"`, `value="pull"`, `value="clone"`, "&lt;script&gt;"} {
		if !strings.Contains(body, s) {
			t.Fatal(s)
		}
	}
	if strings.Contains(body, "<script>") {
		t.Fatal("unescaped result")
	}
	t.Setenv("HOME", t.TempDir())
	const owner = "code-page"
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true})
	defer auth.RemoveAccountForTest(owner)
	session, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{"GET", "POST"} {
		r := httptest.NewRequest(method, "/code?view=git", nil)
		r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
		w := httptest.NewRecorder()
		Handler(w, r)
		if method == "GET" && (w.Code != 200 || !strings.Contains(w.Body.String(), "Code")) || method == "POST" && w.Code != 403 {
			t.Errorf("%s code %d", method, w.Code)
		}
	}
}

func TestGitPublicURL(t *testing.T) {
	for _, repo := range []string{"https://github.com/micro/mu.git", "micro/mu"} {
		cmd, err := command(&GitRequest{Project: "mu", Action: "clone", Repository: repo})
		if err != nil || !strings.HasSuffix(cmd, "clone -- https://github.com/micro/mu.git mu") {
			t.Fatal(cmd, err)
		}
	}
	for _, repo := range []string{"https://github.com.example/a/b", "https://key@github.com/a/b", "https://github.com/a/b?token=key"} {
		if _, err := command(&GitRequest{Project: "mu", Action: "clone", Repository: repo}); err == nil {
			t.Fatal(repo)
		}
	}
}
