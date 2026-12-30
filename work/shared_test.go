package work

import (
	"mu/internal/auth"
	"mu/internal/group"
	"mu/service/tasks"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestSharedWorkPermissions(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "work-owner"
	const member = "work-member"
	const other = "work-other"
	sessions := map[string]string{}
	for _, id := range []string{owner, member, other} {
		auth.SetAccountForTest(&auth.Account{ID: id, Name: id, EmailVerified: true})
		defer auth.RemoveAccountForTest(id)
		sess, err := auth.CreateSession(id)
		if err != nil {
			t.Fatal(err)
		}
		sessions[id] = sess.Token
	}
	g, err := group.Create(owner, "Shared work", false)
	if err != nil {
		t.Fatal(err)
	}
	defer group.Change(g.ID, owner, "delete", "", "")
	defer tasks.DeleteAll(group.Scope(g.ID))
	base := sharedURL(g.ID)
	send := func(actor, path string, v url.Values, code int) string {
		t.Helper()
		method := "GET"
		if v != nil {
			method = "POST"
			v.Set("group", g.ID)
		}
		r := httptest.NewRequest(method, path, strings.NewReader(v.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.AddCookie(&http.Cookie{Name: "session", Value: sessions[actor]})
		r.Header.Set("X-CSRF-Token", auth.CSRFToken(r))
		w := httptest.NewRecorder()
		Handler(w, r)
		if w.Code != code {
			t.Fatalf("%s %s got %d want %d: %.160s", actor, path, w.Code, code, w.Body.String())
		}
		return w.Body.String()
	}
	for _, id := range []string{member, other} {
		if err := group.Change(g.ID, owner, "invite", id, ""); err != nil {
			t.Fatal(err)
		}
		send(id, base, nil, 404)
		if err := group.Change(g.ID, id, "accept", "", ""); err != nil {
			t.Fatal(err)
		}
	}
	if !strings.Contains(send(owner, base+"&view=new", nil, 200), "member:"+member) {
		t.Fatal("missing member")
	}
	assign := url.Values{"action": {"assign"}, "target": {"member:" + member}, "prompt": {"Check <report>"}}
	send(owner, base, url.Values{"action": {"assign"}, "target": {"agent:unknown"}, "prompt": {"Check report"}}, 400)
	send(owner, base, assign, 303)
	ts := tasks.List(group.Scope(g.ID), "")
	if len(ts) != 1 {
		t.Fatal(len(ts))
	}
	if !strings.Contains(send(member, "/work", nil, 200), "Check &lt;report&gt;") {
		t.Fatal("missing assignment")
	}
	done := url.Values{"action": {"done"}, "task": {ts[0].ID}, "result": {"Reviewed"}}
	send(other, base, done, 400)
	send(member, base, done, 303)
	if !strings.Contains(send(owner, base+"&view=history", nil, 200), "Reviewed") {
		t.Fatal("missing result")
	}
	if err := group.Change(g.ID, owner, "remove", member, ""); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(send(member, "/work?view=history", nil, 200), "Check &lt;report&gt;") {
		t.Fatal("former member kept history")
	}
	send(member, base, nil, 404)
	send(member, base, assign, 404)
	send(owner, base, assign, 400)
}
