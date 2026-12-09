package home

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"mu/internal/auth"
	"mu/internal/group"
)

func TestHomeStatusAudienceAndReplies(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner, member, outsider = "status-owner", "status-member", "status-outsider"
	g, err := group.Create(owner, "Household", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, call := range [][]string{{owner, "invite", member}, {member, "accept", ""}} {
		if err := group.Change(g.ID, call[0], call[1], call[2], ""); err != nil {
			t.Fatal(err)
		}
	}

	sessions := map[string]string{}
	for _, id := range []string{owner, member, outsider} {
		auth.SetAccountForTest(&auth.Account{ID: id, Approved: true})
		t.Cleanup(func() { auth.RemoveAccountForTest(id) })
		session, err := auth.CreateSession(id)
		if err != nil {
			t.Fatal(err)
		}
		sessions[id] = session.Token
	}
	post := func(actor, space, action, id, text string, want int) {
		t.Helper()
		form := url.Values{"space": {space}, "status_action": {action}, "note": {id}, "text": {text}}
		r := httptest.NewRequest(http.MethodPost, "/home", strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.AddCookie(&http.Cookie{Name: "session", Value: sessions[actor]})
		r.Header.Set("X-CSRF-Token", auth.CSRFToken(r))
		w := httptest.NewRecorder()
		Handler(w, r)
		if w.Code != want {
			t.Fatalf("%s %s returned %d, want %d: %s", actor, action, w.Code, want, w.Body.String())
		}
	}
	read := func(actor, space string) string {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, statusURL(space), nil)
		r.AddCookie(&http.Cookie{Name: "session", Value: sessions[actor]})
		return statusCard(r, actor, space)
	}

	post(owner, "", "post", "", "Private message", 303)
	post(owner, g.ID, "post", "", "Return the library books <today>", 303)
	var id string
	if err := withStatus(member, g.ID, func(note *homeStatus) (bool, error) {
		id = note.ID
		return false, nil
	}); err != nil {
		t.Fatal(err)
	}
	post(outsider, g.ID, "reply", id, "Cannot enter", 404)
	post(member, g.ID, "edit", id, "Cannot edit", 403)
	post(member, g.ID, "reply", id, "I can take them.", 303)
	shared := read(member, g.ID)
	if !strings.Contains(shared, "Return the library books &lt;today&gt;") || !strings.Contains(shared, "I can take them.") ||
		strings.Contains(shared, "Private message") || strings.Contains(read(outsider, g.ID), "library books") {
		t.Fatal("group note or reply was exposed to the wrong audience")
	}
	if !strings.Contains(read(owner, ""), "Private message") || strings.Contains(read(owner, ""), "library books") {
		t.Fatal("personal Home and the group note must stay separate")
	}
	post(owner, g.ID, "post", id, "New note", 303)
	post(member, g.ID, "reply", id, "Stale reply", 409)
	if err := group.Change(g.ID, owner, "remove", member, ""); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(read(member, g.ID), "New note") {
		t.Fatal("a removed member can still read a note")
	}
}
