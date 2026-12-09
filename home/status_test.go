package home

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"mu/internal/auth"
	"mu/internal/group"
	"mu/internal/user"
)

func TestHomeStatusAudiencesAndPerPersonUpdates(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner, member, outsider = "status-owner", "status-member", "status-outsider"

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
	post := func(actor, space, text string, want int) {
		t.Helper()
		form := url.Values{"space": {space}, "status_action": {"update"}, "text": {text}}
		r := httptest.NewRequest(http.MethodPost, "/home", strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.AddCookie(&http.Cookie{Name: "session", Value: sessions[actor]})
		r.Header.Set("X-CSRF-Token", auth.CSRFToken(r))
		w := httptest.NewRecorder()
		Handler(w, r)
		if w.Code != want {
			t.Fatalf("%s in %s returned %d, want %d: %s", actor, space, w.Code, want, w.Body.String())
		}
	}
	read := func(actor, space string) string {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, statusURL(space), nil)
		r.AddCookie(&http.Cookie{Name: "session", Value: sessions[actor]})
		acc, _ := auth.GetAccount(actor)
		return statusCard(r, acc)
	}

	t.Cleanup(func() { user.DeleteProfile(owner) })
	if err := user.SetStatus(owner, "Public profile update"); err != nil {
		t.Fatal(err)
	}

	post(owner, "", "Private message", 303)
	if !strings.Contains(read(owner, ""), "Private message") {
		t.Fatal("a home without a group should host its own status")
	}
	g, err := group.Create(owner, "Household", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, call := range [][]string{{owner, "invite", member}, {member, "accept", ""}} {
		if err := group.Change(g.ID, call[0], call[1], call[2], ""); err != nil {
			t.Fatal(err)
		}
	}

	post(owner, "", "A stale private form", 409)
	post(owner, g.ID, "Return the library books <today>", 303)
	post(outsider, g.ID, "Cannot enter", 404)
	post(member, g.ID, "I can take them.", 303)
	shared := read(member, g.ID)
	if !strings.Contains(shared, "Return the library books &lt;today&gt;") || !strings.Contains(shared, "I can take them.") ||
		strings.Contains(shared, "Private message") || strings.Contains(read(outsider, g.ID), "library books") {
		t.Fatal("group status was exposed to the wrong audience")
	}
	if !strings.Contains(read(owner, ""), "library books") || strings.Contains(read(owner, ""), "Private message") || user.Status(owner) != "Public profile update" {
		t.Fatal("personal and group updates must stay separate from public profile status")
	}
	post(owner, g.ID, "Books returned", 303)
	if next := read(member, g.ID); !strings.Contains(next, "Books returned") ||
		!strings.Contains(next, "I can take them.") || strings.Contains(next, "library books") {
		t.Fatal("an update should replace only that author's line")
	}
	if err := group.Change(g.ID, owner, "remove", member, ""); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(read(member, g.ID), "Books returned") {
		t.Fatal("a removed member can still read updates")
	}
	other, err := group.Create(owner, "Another house", false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(read(owner, ""), "Choose your Home group") {
		t.Fatal("Home should not pick a house on the account's behalf when there are several")
	}
	if err := auth.SetHomeGroup(owner, g.ID); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(read(owner, ""), "Books returned") ||
		strings.Contains(read(owner, other.ID), "Books returned") ||
		!strings.Contains(read(owner, ""), "Books returned") {
		t.Fatal("visiting a different house should not change the primary Home")
	}
}
