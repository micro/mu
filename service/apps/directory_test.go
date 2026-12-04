package apps

import (
	"mu/internal/auth"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDirectoryFiltersAndOrdering(t *testing.T) {
	now := time.Now()
	list := []*App{
		{Slug: "z", Name: "Zebra", AuthorID: "me", Tags: "maths,year-1", UpdatedAt: now, CreatedAt: now, Price: 0},
		{Slug: "a", Name: "Alpha", AuthorID: "other", Public: true, Tags: "maths", Installs: 10, UpdatedAt: now.Add(-time.Hour), CreatedAt: now.Add(time.Hour), Price: 5},
		{Slug: "secret", Name: "Secret Maths", AuthorID: "other", Tags: "private-tag"},
	}
	for _, tc := range []struct {
		v    directoryView
		want string
	}{
		{directoryView{}, "z,a"},
		{directoryView{order: "name"}, "a,z"},
		{directoryView{order: "popular"}, "a,z"},
		{directoryView{order: "newest"}, "a,z"},
		{directoryView{query: "ZEBRA", tag: "maths", scope: "mine", pricing: "free"}, "z"},
		{directoryView{scope: "community", pricing: "paid"}, "a"},
		{directoryView{tag: "year-1"}, "z"},
		{directoryView{query: "secret"}, ""},
	} {
		var got []string
		for _, a := range directoryApps(list, "me", tc.v) {
			got = append(got, a.Slug)
		}
		if strings.Join(got, ",") != tc.want {
			t.Fatalf("%+v: %v want %s", tc.v, got, tc.want)
		}
	}
	if got := directoryApps(list, "", directoryView{}); len(got) != 1 || got[0].Slug != "a" {
		t.Fatal("private apps leaked")
	}
}
func TestDirectoryControlsAndEscaping(t *testing.T) {
	list := []*App{{Slug: "maths", Name: "<b>Maths</b>", Description: "<script>alert(1)</script>", Tags: "maths", Public: true}}
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/apps?tag=maths&sort=name", nil)
	appDirectory(w, r, list, nil)
	body := w.Body.String()
	for _, want := range []string{`method="POST"`, `name="q"`, `name="sort"`, `class="card-grid app-directory-grid"`, `app-description text-secondary`, `&lt;b&gt;Maths&lt;/b&gt;`, `value="name" selected`} {
		if !strings.Contains(body, want) {
			t.Fatal("missing", want)
		}
	}
	if strings.Contains(body, "More filters") {
		t.Fatal("unexpected advanced filter disclosure")
	}
	if strings.Contains(body, "<script>alert(1)</script>") {
		t.Fatal("unescaped description")
	}
	auth.SetAccountForTest(&auth.Account{ID: "directory-test", Approved: true})
	defer auth.RemoveAccountForTest("directory-test")
	sess, err := auth.CreateSession("directory-test")
	if err != nil {
		t.Fatal(err)
	}
	defer auth.EndSession(sess.Token)
	w = httptest.NewRecorder()
	r = httptest.NewRequest("POST", "/apps", strings.NewReader("q=secret"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.AddCookie(&http.Cookie{Name: "session", Value: sess.Token})
	appDirectory(w, r, list, nil)
	if w.Code != 403 {
		t.Fatal("search missing CSRF accepted", w.Code)
	}
}

func TestKidsCategoryDoesNotExposeOtherApps(t *testing.T) {
	list := []*App{{Slug: "kids-app", Tags: "kids,reading", Public: true}, {Slug: "tool", Public: true}, {Slug: "secret", Tags: "kids", AuthorID: "other"}}
	got := directoryApps(list, "owner", directoryView{category: "kids"})
	if len(got) != 1 || got[0].Slug != "kids-app" {
		t.Fatalf("kids category: %+v", got)
	}
	got = directoryApps(list, "owner", directoryView{category: "other"})
	if len(got) != 1 || got[0].Slug != "tool" {
		t.Fatalf("other category: %+v", got)
	}
}
