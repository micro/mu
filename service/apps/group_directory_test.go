package apps

import (
	"encoding/json"
	"mu/internal/auth"
	"mu/internal/group"
	"mu/internal/service"
	"mu/service/groups"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGroupDirectoryForApps(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := service.Register(groups.Spec); err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{"Read", "Update", "Create"} {
		if appMethodAllowed("groups", method) {
			t.Fatal(method)
		}
	}
	const owner = "sdk-directory-a"
	const other = "sdk-directory-b"
	for _, id := range []string{owner, other} {
		auth.SetAccountForTest(&auth.Account{ID: id, Approved: true})
		t.Cleanup(func() { auth.RemoveAccountForTest(id) })
	}
	s, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { auth.EndSession(s.Token) })
	var mine string
	for _, id := range []string{owner, other} {
		g, err := group.Create(id, "Circle "+id, false)
		if err != nil {
			t.Fatal(err)
		}
		if id == owner {
			mine = g.ID
		}
		t.Cleanup(func() { group.Change(g.ID, id, "delete", "", "") })
	}
	for _, code := range []int{401, 403, 200} {
		r := httptest.NewRequest("POST", "/apps/example/sdk/service", strings.NewReader(`{"service":"groups","method":"List","args":{"account_id":"sdk-directory-b"}}`))
		r.Header.Set("Content-Type", "application/json")
		if code != 401 {
			r.AddCookie(&http.Cookie{Name: "session", Value: s.Token})
		}
		if code == 200 {
			r.Header.Set("X-CSRF-Token", auth.CSRFToken(r))
		}
		w := httptest.NewRecorder()
		handleSDKService(w, r, "example")
		if w.Code != code {
			t.Fatalf("want %d got %d: %s", code, w.Code, w.Body.String())
		}
		if code == 200 {
			var out map[string][]map[string]string
			if json.Unmarshal(w.Body.Bytes(), &out) != nil || len(out) != 1 || len(out["groups"]) != 1 || len(out["groups"][0]) != 2 || out["groups"][0]["id"] != mine || out["groups"][0]["name"] != "Circle "+owner {
				t.Fatal("unexpected app projection", w.Body.String())
			}
		}
	}
}
