package home

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"mu/internal/auth"
)

func TestFeedSettingsAccountJourney(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	owner, other := "feed-settings-owner", "feed-settings-other"
	for _, id := range []string{owner, other} {
		auth.SetAccountForTest(&auth.Account{ID: id, Approved: true})
		defer auth.RemoveAccountForTest(id)
	}

	request := func(account, method, target string, params url.Values, csrf bool) *httptest.ResponseRecorder {
		t.Helper()
		session, err := auth.CreateSession(account)
		if err != nil {
			t.Fatal(err)
		}
		defer auth.EndSession(session.Token)
		r := httptest.NewRequest(method, target, strings.NewReader(params.Encode()))
		r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if csrf {
			r.Header.Set("X-CSRF-Token", auth.CSRFToken(r))
		}
		w := httptest.NewRecorder()
		Handler(w, r)
		return w
	}
	const edit = "/home?view=feed&edit=1"
	initial := request(owner, "GET", feedURL, nil, false)
	if initial.Code != 200 || !strings.Contains(initial.Body.String(), `href="/home?view=feed&amp;edit=1" class="btn btn-primary">Edit feed</a>`) || !strings.Contains(initial.Body.String(), `id="home-blog"`) {
		t.Fatal("initial Feed is missing its controls or default Blog card")
	}
	form := url.Values{"action": {"save"}, "hidden": {"blog", "not-a-card"}, "markets": {"BTC", "not-a-symbol", "BTC"}}
	if w := request(owner, "POST", edit, form, false); w.Code != http.StatusForbidden {
		t.Fatalf("missing CSRF accepted: %d", w.Code)
	}
	if w := request(owner, "POST", edit, form, true); w.Code != 303 || w.Header().Get("Location") != feedURL {
		t.Fatalf("save failed: %d %s", w.Code, w.Body.String())
	}
	prefs := auth.FeedSettings(owner)
	if strings.Join(prefs.Hidden, ",") != "blog" || strings.Join(prefs.Markets, ",") != "BTC" {
		t.Fatalf("unexpected preferences: %+v", prefs)
	}
	if strings.Contains(request(owner, "GET", feedURL, nil, false).Body.String(), `id="home-blog"`) ||
		!strings.Contains(request(other, "GET", feedURL, nil, false).Body.String(), `id="home-blog"`) {
		t.Fatal("card visibility was not applied to the right account")
	}
	if w := request(owner, "POST", edit, url.Values{"action": {"reset"}}, true); w.Code != 303 {
		t.Fatalf("reset failed: %d", w.Code)
	}
	if !strings.Contains(request(owner, "GET", feedURL, nil, false).Body.String(), `id="home-blog"`) {
		t.Fatal("reset did not restore the default Feed")
	}
}
