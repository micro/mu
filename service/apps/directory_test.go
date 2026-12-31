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
		{Slug: "z", Name: "Zebra", AuthorID: "me", Public: true, Tags: "maths,year-1", UpdatedAt: now, CreatedAt: now, Price: 0},
		{Slug: "personal", Name: "Personal List", AuthorID: "me"},
		{Slug: "a", Name: "Alpha", AuthorID: "other", Public: true, Tags: "maths", Installs: 10, UpdatedAt: now.Add(-time.Hour), CreatedAt: now.Add(time.Hour), Price: 5},
		{Slug: "secret", Name: "Secret Maths", AuthorID: "other", Tags: "private-tag"},
	}
	for _, tc := range []struct {
		v    directoryView
		want string
	}{
		{directoryView{}, "a,z"}, {directoryView{order: "updated"}, "z,a"},
		{directoryView{order: "name"}, "a,z"},
		{directoryView{order: "popular"}, "a,z"},
		{directoryView{order: "newest"}, "a,z"},
		{directoryView{query: "personal"}, ""},
		{directoryView{query: "personal", scope: "mine"}, "personal"},
		{directoryView{query: "ZEBRA", tag: "maths", scope: "mine", pricing: "free"}, "z"},
		{directoryView{scope: "community", pricing: "paid"}, "a"},
		{directoryView{tag: "year-1"}, "z"},
		{directoryView{tag: "year-1", scope: "mine"}, "z"},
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
	if got := directoryApps(list, "", directoryView{}); len(got) != 2 || got[0].Slug != "a" || got[1].Slug != "z" {
		t.Fatal("private apps leaked")
	}
}
func TestDirectoryControlsAndEscaping(t *testing.T) {
	list := []*App{{Slug: "maths", Name: "<b>Maths</b>", Description: "<script>alert(1)</script>", Tags: "maths", Public: true}}
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/apps?tag=maths&sort=name", nil)
	appDirectory(w, r, list, nil)
	body := w.Body.String()
	for _, want := range []string{`<h1>Apps</h1>`, "Find tools for everyday tasks, learning and play.", `method="POST"`, `name="q"`, `name="sort"`, `class="card-grid app-directory-grid"`, `app-description text-secondary`, `&lt;b&gt;Maths&lt;/b&gt;`, `name="sort" value="name"`} {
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

func TestDirectoryFilterRedirect(t *testing.T) {
	list := []*App{{Slug: "kids-app", Name: "Kids App", Tags: "kids", Public: true}, {Slug: "other-app", Name: "Other App", Public: true}}
	for _, tc := range []struct{ body, location string }{
		{"category=kids&category=other&sort=name&_csrf=secret", "/apps?category=kids&sort=name"},
		{"category=other&scope=mine&tag=reading&pricing=free&sort=newest&author=owner", "/apps?author=owner&category=other&pricing=free&scope=mine&sort=newest&tag=reading"},
		{"category=&category=kids", "/apps"},
	} {
		r := httptest.NewRequest(http.MethodPost, "/apps", strings.NewReader(tc.body))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		appDirectory(w, r, list, nil)
		if w.Code != http.StatusSeeOther || w.Header().Get("Location") != tc.location {
			t.Fatalf("redirect: %d %s", w.Code, w.Header().Get("Location"))
		}
		// Both the redirect and a later Back/reload are ordinary GET requests.
		for i := 0; i < 2; i++ {
			w = httptest.NewRecorder()
			appDirectory(w, httptest.NewRequest(http.MethodGet, tc.location, nil), list, nil)
			if w.Code != 200 {
				t.Fatal(w.Code)
			}
			if tc.location == "/apps?category=kids&sort=name" && (!strings.Contains(w.Body.String(), "Kids App") || strings.Contains(w.Body.String(), "Other App")) {
				t.Fatal("filtered view was not restored")
			}
		}
	}
	r := httptest.NewRequest(http.MethodPost, "/apps", strings.NewReader("q=private+words&category=kids"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	appDirectory(w, r, list, nil)
	if w.Code != 200 || w.Header().Get("Location") != "" {
		t.Fatal("typed search must stay out of URLs")
	}
}

func TestDirectoryDimensionSearch(t *testing.T) {
	list := []*App{{Slug: "deep-field", Name: "Deep Field — 3D Space Explorer", Public: true}, {Slug: "three-d", Name: "3-D Lab", Public: true}, {Slug: "notes", Name: "Notes", Public: true}}
	for _, q := range []string{"3d", "3D", "3-d", "3 D", " 3D ", "deep-field", "deep field"} {
		got := directoryApps(list, "", directoryView{query: q})
		want := 2
		if strings.HasPrefix(q, "deep") {
			want = 1
		}
		if len(got) != want {
			t.Errorf("%q: got %d want %d", q, len(got), want)
		}
	}
}

func TestUtilitiesCategoryKeepsSearchAndOwnedAppsDiscoverable(t *testing.T) {
	list := []*App{
		{Slug: "brief", Name: "Personal Brief", Public: true},
		{Slug: "unix", Name: "Unix Time", Public: true, Tags: "time, Utilities"},
		{Slug: "mine", Name: "My Converter", AuthorID: "owner", Tags: "utility"},
		{Slug: "kids", Name: "Kids Maths", Public: true, Tags: "kids,utilities"},
		{Slug: "secret", Name: "Private Converter", AuthorID: "other", Tags: "utilities"},
	}
	for _, tc := range []struct {
		view directoryView
		want string
	}{
		{directoryView{}, "kids,brief,unix"},
		{directoryView{category: "kids"}, "kids"},
		{directoryView{category: "utilities"}, "unix"},
		{directoryView{category: "utilities", query: "converter"}, ""},
		{directoryView{category: "utilities", query: "converter", scope: "mine"}, "mine"},
		{directoryView{query: "unix"}, "unix"},
		{directoryView{scope: "mine"}, "mine"},
		{directoryView{tag: "utilities"}, "kids,unix"},
		{directoryView{category: "other"}, "brief"},
	} {
		var got []string
		tc.view.order = "name"
		for _, a := range directoryApps(list, "owner", tc.view) {
			got = append(got, a.Slug)
		}
		if strings.Join(got, ",") != tc.want {
			t.Fatalf("%+v: %v want %s", tc.view, got, tc.want)
		}
	}
}

func TestExplorePinControlsAndSingleMenu(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const reader, author = "directory-pin-reader", "directory-pin-author"
	for _, id := range []string{reader, author} {
		auth.SetAccountForTest(&auth.Account{ID: id, Approved: true})
		defer auth.RemoveAccountForTest(id)
	}
	record, err := CreateApp(author, "Directory fixture", "directory-pin-fixture", "", "", "<p>Test</p>", "", 0, true)
	if err != nil {
		t.Fatal(err)
	}
	paid, err := CreateApp(author, "Paid fixture", "directory-pin-paid", "", "", "<p>Test</p>", "", 1, true)
	if err != nil {
		t.Fatal(err)
	}
	session, err := auth.CreateSession(reader)
	if err != nil {
		t.Fatal(err)
	}
	defer auth.EndSession(session.Token)
	request := func(method, path, body string, json bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("X-CSRF-Token", auth.CSRFToken(r))
		if json {
			r.Header.Set("Accept", "application/json")
		}
		w := httptest.NewRecorder()
		Handler(w, r)
		return w
	}
	viewer, err := auth.GetAccount(reader)
	if err != nil {
		t.Fatal(err)
	}
	render := func() string {
		r := httptest.NewRequest(http.MethodGet, "/apps", nil)
		r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
		w := httptest.NewRecorder()
		appDirectory(w, r, []*App{record, paid}, viewer)
		return w.Body.String()
	}
	body := render()
	explore, mine := strings.Index(body, ">All apps</a>"), strings.Index(body, ">My apps</a>")
	if explore < 0 || mine <= explore {
		t.Fatal("All apps must precede My apps")
	}
	_, cards, _ := strings.Cut(body, `class="card-grid app-directory-grid"`)
	if strings.Count(cards, `class="action-menu record-actions-menu"`) != 2 ||
		strings.Contains(cards, `class="action-menu"`) || !strings.Contains(cards, ">Report</a>") {
		t.Fatal("Report must be a direct item in the single app menu")
	}
	if strings.Count(body, `data-home-shortcut-form`) != 1 || !strings.Contains(body, `name="shortcut" value="add"`) {
		t.Fatal("only the free app should offer direct pinning")
	}
	w := request(http.MethodPost, "/apps/"+record.Slug+"/home", "shortcut=add&return=explore", true)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"pinned":true`) {
		t.Fatalf("pin response %d: %s", w.Code, w.Body.String())
	}
	if !strings.Contains(render(), `name="shortcut" value="remove"`) {
		t.Fatal("catalogue did not reflect saved shortcut")
	}
	w = request(http.MethodPost, "/apps/"+record.Slug+"/home", "shortcut=remove&return=explore", false)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/apps" {
		t.Fatalf("normal form should return to Explore: %d %s", w.Code, w.Header().Get("Location"))
	}
	w = request(http.MethodPost, "/apps/"+record.Slug+"/home", "shortcut=add&return=https%3A%2F%2Fexample.com", false)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/apps/"+record.Slug {
		t.Fatal("unexpected redirect outside the app")
	}
}

func TestAppCategoryPicker(t *testing.T) {
	for _, active := range []string{"explore", "mine"} {
		if strings.Contains(appViews(active), "Kids") {
			t.Fatal("Kids belongs to Home and the category picker")
		}
	}
	list := []*App{{Name: "Calculator", Slug: "calc", Public: true, Tags: "utility"}, {Name: "Counting", Slug: "count", Public: true, Tags: "kids"}}
	for _, viewer := range []*auth.Account{nil, {ID: "owner"}} {
		w := httptest.NewRecorder()
		appDirectory(w, httptest.NewRequest("GET", "/apps?category=utilities", nil), list, viewer)
		body := w.Body.String()
		for _, want := range []string{`<select name="category"`, `value="utilities" selected`, `value="kids">Kids`, `value="other">Other`, "Calculator"} {
			if !strings.Contains(body, want) {
				t.Errorf("missing %q", want)
			}
		}
		if strings.Count(body, `name="category"`) != 1 || strings.Contains(body, "Counting") {
			t.Error("ambiguous or unfiltered directory")
		}
	}
}
