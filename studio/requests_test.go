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
	for _, id := range []string{"requester", "builder"} {
		auth.SetAccountForTest(&auth.Account{ID: id, Approved: true})
		defer auth.RemoveAccountForTest(id)
	}
	sessions := map[string]string{}
	for _, id := range []string{"requester", "builder"} {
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
	if get.Code != 200 || !strings.Contains(get.Body.String(), `name="title"`) || strings.Contains(get.Body.String(), "<iframe") {
		t.Fatal("native board unavailable")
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
