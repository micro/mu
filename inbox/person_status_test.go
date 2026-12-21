package inbox

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"mu/internal/auth"
	"mu/internal/user"
	"mu/service/apps"
)

func TestPublicProfileStatusAndInlineOwnerEditor(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "profile-status-owner"
	const viewer = "profile-status-viewer"
	const path = "/@" + owner
	person := &auth.Account{ID: owner, Name: "Status author", Approved: true, Avatar: "data:image/jpeg;base64,abcd"}
	auth.SetAccountForTest(person)
	defer auth.RemoveAccountForTest(owner)
	auth.SetAccountForTest(&auth.Account{ID: viewer, Approved: true})
	defer auth.RemoveAccountForTest(viewer)
	defer user.DeleteProfile(owner)

	ownerSession, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	viewerSession, err := auth.CreateSession(viewer)
	if err != nil {
		t.Fatal(err)
	}
	get := func(token string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.Header.Set("Accept", "text/html")
		if token != "" {
			r.AddCookie(&http.Cookie{Name: "session", Value: token})
		}
		w := httptest.NewRecorder()
		PersonHandler(w, r)
		return w
	}
	post := func(token, status string, csrf, publish bool) *httptest.ResponseRecorder {
		form := url.Values{"action": {"status"}, "status": {status}}
		if publish {
			form.Set("public", "1")
		}
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if token != "" {
			r.AddCookie(&http.Cookie{Name: "session", Value: token})
		}
		if csrf {
			r.Header.Set("X-CSRF-Token", auth.CSRFToken(r))
		}
		w := httptest.NewRecorder()
		PersonHandler(w, r)
		return w
	}

	// An existing public-status label is not an invitation to open previously
	// private accounts. The guest projection still requires visible work.
	const status = "Working on <Micro> & friends"
	if w := post(ownerSession.Token, status, true, false); w.Code != http.StatusSeeOther || user.Status(owner) != status || user.PublicStatus(owner) != "" {
		t.Fatalf("legacy save should remain private: %d %s", w.Code, w.Body.String())
	}
	if w := get(""); w.Code == http.StatusOK || strings.Contains(w.Body.String(), "Working on") {
		t.Fatal("a status alone exposed a non-public profile")
	}
	created, err := apps.CreateApp(owner, "Status profile app", "status-profile-app", "", "", "<p>Public app</p>", "", 0, true)
	if err != nil {
		t.Fatal(err)
	}
	defer apps.DeleteApp(created.Slug)

	// The old status stays private until the owner explicitly saves it, even
	// when the profile already has a public publication.
	if w := get(""); w.Code != http.StatusOK || strings.Contains(w.Body.String(), "Working on") {
		t.Fatalf("legacy status must not be published: %d %s", w.Code, w.Body.String())
	}
	if w := get(ownerSession.Token); !strings.Contains(w.Body.String(), "Save to show your status on your public profile.") {
		t.Fatal("owner must be told how to publish the legacy status")
	}
	if w := post(ownerSession.Token, status, true, true); w.Code != http.StatusSeeOther || user.PublicStatus(owner) != status {
		t.Fatalf("publishing unchanged legacy text: %d %s", w.Code, w.Body.String())
	}

	// Both readers see the same escaped public status, but only the owner
	// gets an editable input. Do not expose private identity or relationship.
	const escaped = "Working on &lt;Micro&gt; &amp; friends"
	for _, token := range []string{"", viewerSession.Token} {
		w := get(token)
		body := w.Body.String()
		if w.Code != http.StatusOK || !strings.Contains(body, `<p class="profile-status-text">`+escaped+`</p>`) {
			t.Fatalf("status missing for reader: %d %s", w.Code, body)
		}
		if strings.Contains(body, `id="profile-status"`) || strings.Contains(body, person.Avatar) {
			t.Fatal("private owner controls or photo leaked to reader")
		}
		if token == "" && (strings.Contains(body, "Here now") || strings.Contains(body, "Conversations with") || strings.Contains(body, "Edit profile")) {
			t.Fatal("guest received authenticated profile content")
		}
	}
	w := get(ownerSession.Token)
	body := w.Body.String()
	if w.Code != http.StatusOK || !strings.Contains(body, `id="profile-status"`) || !strings.Contains(body, `name="public" value="1"`) || !strings.Contains(body, `value="`+escaped+`"`) || strings.Contains(body, `<p class="profile-status-text">`) || strings.Contains(body, "<summary>Edit status</summary>") {
		t.Fatalf("owner must edit the status directly, without a duplicate display: %d %s", w.Code, body)
	}
	if w := post(viewerSession.Token, "Not mine", true, true); w.Code != http.StatusForbidden {
		t.Fatalf("non-owner save: %d", w.Code)
	}
	if w := post(ownerSession.Token, "Missing CSRF", false, true); w.Code != http.StatusForbidden {
		t.Fatalf("missing CSRF: %d", w.Code)
	}
	post("", "Anonymous overwrite", false, true)
	if user.Status(owner) != status {
		t.Fatal("unauthorised request changed the status")
	}

	// Clearing the inline field and saving removes the public status.
	if w := post(ownerSession.Token, "", true, true); w.Code != http.StatusSeeOther || user.Status(owner) != "" || user.PublicStatus(owner) != "" {
		t.Fatalf("clear: %d %s", w.Code, w.Body.String())
	}
	if w := get(""); w.Code != http.StatusOK || strings.Contains(w.Body.String(), `<p class="profile-status-text">`) {
		t.Fatal("empty status should be omitted for readers")
	}
}
