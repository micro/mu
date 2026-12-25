package studio

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"mu/internal/auth"
	"mu/internal/userdb"
)

func TestNativeRequestsWithoutCatalogue(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, id := range []string{"requester", "builder", "muted"} {
		auth.SetAccountForTest(&auth.Account{ID: id, Approved: true, Banned: id == "muted"})
		defer auth.RemoveAccountForTest(id)
	}
	sessions := map[string]string{}
	for _, id := range []string{"requester", "builder", "muted"} {
		session, err := auth.CreateSession(id)
		if err != nil {
			t.Fatal(err)
		}
		sessions[id] = session.Token
		defer auth.EndSession(session.Token)
	}
	do := func(method, path, owner string, form url.Values, csrf bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(form.Encode()))
		if token := sessions[owner]; token != "" {
			r.AddCookie(&http.Cookie{Name: "session", Value: token})
		}
		if method == "POST" {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			if csrf {
				r.Header.Set("X-CSRF-Token", auth.CSRFToken(r))
			}
		}
		w := httptest.NewRecorder()
		Handler(w, r)
		return w
	}
	get := do("GET", requestsURL, "requester", nil, false)
	_, afterMain, hasMain := strings.Cut(get.Body.String(), "<main>")
	main, _, hasEnd := strings.Cut(afterMain, "</main>")
	if get.Code != 200 || !hasMain || !hasEnd || !strings.Contains(main, `name="title"`) || strings.Contains(main, "<iframe") {
		t.Fatalf("native board unavailable: status %d", get.Code)
	}
	if !strings.Contains(get.Body.String(), `href="/home#command-input"`) {
		t.Fatal("shared Micro conversation link missing")
	}
	guest := do("GET", requestsURL, "", nil, false)
	if guest.Code != 200 || strings.Contains(guest.Body.String(), `name="title"`) {
		t.Fatal("guest response incorrect")
	}
	form := url.Values{"action": {"create"}, "title": {"<script>Test</script>"}, "body": {"Build a useful app"}}
	if w := do("POST", requestsURL, "requester", form, false); w.Code != 403 {
		t.Fatalf("CSRF status %d", w.Code)
	}
	if w := do("POST", requestsURL, "", form, false); w.Code != 303 {
		t.Fatalf("guest write status %d", w.Code)
	}
	w := do("POST", requestsURL, "requester", form, true)
	if w.Code != 303 {
		t.Fatalf("create %d: %s", w.Code, w.Body.String())
	}
	path := w.Header().Get("Location")
	parsed, err := url.Parse(path)
	if err != nil {
		t.Fatal(err)
	}
	id := parsed.Query().Get("request")
	if id == "" {
		t.Fatal("missing request id")
	}
	guest = do("GET", path, "", nil, false)
	if guest.Code != 200 || strings.Contains(guest.Body.String(), "<script>Test</script>") || !strings.Contains(guest.Body.String(), "&lt;script&gt;Test&lt;/script&gt;") {
		t.Fatal("missing escaped public record")
	}
	if w = do("POST", requestsURL, "builder", url.Values{"action": {"close"}, "request": {id}}, true); w.Code != 403 {
		t.Fatalf("not owner: %d", w.Code)
	}
	if w = do("POST", requestsURL, "builder", url.Values{"action": {"reply"}, "request": {id}, "body": {"I can help"}}, true); w.Code != 303 {
		t.Fatalf("reply: %d", w.Code)
	}
	if w = do("POST", requestsURL, "requester", url.Values{"action": {"close"}, "request": {id}}, true); w.Code != 303 {
		t.Fatalf("close: %d", w.Code)
	}
	rec, err := userdb.Get(requestsNS, "", "posts", id)
	if err != nil || !rec.Public || rec.Owner != "requester" || !requestClosed(*rec) {
		t.Fatalf("bad record: %+v %v", rec, err)
	}
	if w = do("GET", path, "builder", nil, false); !strings.Contains(w.Body.String(), "I can help") {
		t.Fatal("reply missing")
	}
	// More than a full native page, including unrelated and private replies.
	for i := 0; i < 100; i++ {
		if _, err = userdb.Create(requestsNS, "builder", "replies", map[string]interface{}{"post": id, "text": fmt.Sprintf("Reply-%03d", i)}, true); err != nil {
			t.Fatal(err)
		}
	}
	for _, fields := range []struct {
		post, text string
		public     bool
	}{{id, "PRIVATE-REPLY", false}, {"other", "UNRELATED-REPLY", true}} {
		if _, err = userdb.Create(requestsNS, "builder", "replies", map[string]interface{}{"post": fields.post, "text": fields.text}, fields.public); err != nil {
			t.Fatal(err)
		}
	}
	w = do("GET", path, "builder", nil, false)
	body := w.Body.String()
	if w.Code != 200 || !strings.Contains(body, "Reply-099") || !strings.Contains(body, "&amp;replies=30") || strings.Contains(body, "Reply-000") || strings.Contains(body, "PRIVATE-REPLY") || strings.Contains(body, "UNRELATED-REPLY") {
		t.Fatal("incorrect first reply page")
	}
	w = do("GET", path+"&replies=90", "builder", nil, false)
	body = w.Body.String()
	if w.Code != 200 || !strings.Contains(body, "Reply-000") || !strings.Contains(body, "I can help") || !strings.Contains(body, "&amp;replies=60") || strings.Contains(body, "Older replies") || strings.Contains(body, "Reply-099") {
		t.Fatal("incorrect last reply page")
	}
	// Muted users can still see their own posts; guests and other accounts
	// must not see them, and hidden records cannot occupy public pages.
	w = do("POST", requestsURL, "muted", url.Values{"action": {"create"}, "title": {"MUTED-POST"}, "body": {"Muted request"}}, true)
	if w.Code != 303 {
		t.Fatalf("muted author's own post: %d", w.Code)
	}
	mutedPath := w.Header().Get("Location")
	if w = do("GET", mutedPath, "muted", nil, false); w.Code != 200 || !strings.Contains(w.Body.String(), "MUTED-POST") {
		t.Fatal("muted author's own detail missing")
	}
	for _, viewer := range []string{"", "builder"} {
		if w = do("GET", mutedPath, viewer, nil, false); w.Code != 404 {
			t.Fatalf("muted detail shown to %q: %d", viewer, w.Code)
		}
		if w = do("GET", requestsURL, viewer, nil, false); strings.Contains(w.Body.String(), "MUTED-POST") {
			t.Fatalf("muted list shown to %q", viewer)
		}
	}
	for i := 0; i < 35; i++ {
		if _, err = userdb.Create(requestsNS, "muted", "replies", map[string]interface{}{"post": id, "text": "MUTED-REPLY"}, true); err != nil {
			t.Fatal(err)
		}
	}
	w = do("GET", path, "", nil, false)
	if strings.Contains(w.Body.String(), "MUTED-REPLY") || !strings.Contains(w.Body.String(), "Reply-099") {
		t.Fatal("muted replies exposed or crowded first page")
	}
	w = do("GET", path, "muted", nil, false)
	if !strings.Contains(w.Body.String(), "MUTED-REPLY") {
		t.Fatal("muted author cannot view own reply")
	}
	private, err := userdb.Create(requestsNS, "requester", "posts", map[string]interface{}{"title": "PRIVATE-REQUEST"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if w = do("GET", requestsURL, "requester", nil, false); strings.Contains(w.Body.String(), "PRIVATE-REQUEST") {
		t.Fatal("private record shown")
	}
	if w = do("GET", requestURL(private.ID), "requester", nil, false); w.Code != 404 {
		t.Fatalf("private details %d", w.Code)
	}
	if err = ForgetRequests("requester"); err != nil {
		t.Fatal(err)
	}
	if _, err = userdb.Get(requestsNS, "", "posts", id); err == nil {
		t.Fatal("deleted owner retained")
	}
}
