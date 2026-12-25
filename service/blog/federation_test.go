package blog

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mu/internal/auth"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type federationTransport func(*http.Request) (*http.Response, error)

func (f federationTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestFederatedFollow(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("MU_DOMAIN", "local.example")
	t.Setenv("BLOG_FEDERATE_USERS", "writer,reader")
	auth.SetAccountForTest(&auth.Account{ID: "writer", Approved: true})
	defer auth.RemoveAccountForTest("writer")
	const remote = "https://remote.example/@reader"
	const local = "https://local.example/@writer"
	pk, e := actorKey("reader", remote)
	if e != nil {
		t.Fatal(e)
	}
	pk["id"] = apBaseURL() + "/@reader#main-key"
	actor, _ := json.Marshal(map[string]any{"id": remote, "inbox": remote + "/inbox", "publicKey": pk})
	old := apClient
	defer func() { apClient = old }()
	accepted := 0
	apClient = &http.Client{Transport: federationTransport(func(r *http.Request) (*http.Response, error) {
		response := func(code int, body string) *http.Response {
			return &http.Response{StatusCode: code, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}
		}
		switch r.URL.String() {
		case remote:
			return response(200, string(actor)), nil
		case remote + "/inbox":
			var a struct{ Type string }
			if json.NewDecoder(r.Body).Decode(&a) != nil || a.Type != "Accept" || r.Header.Get("Signature") == "" {
				t.Fatal("invalid Accept")
			}
			accepted++
			return response(202, ""), nil
		case local + "/inbox":
			b, _ := io.ReadAll(r.Body)
			r.Body = io.NopCloser(bytes.NewReader(b))
			w := httptest.NewRecorder()
			InboxHandler(w, r)
			return w.Result(), nil
		}
		t.Fatal("unexpected destination")
		return nil, nil
	})}
	activity := map[string]string{"type": "Follow", "id": remote + "/follow/1", "actor": remote, "object": local}
	send := func(a any) {
		t.Helper()
		if e := deliver(context.Background(), "reader", local+"/inbox", a); e != nil {
			t.Fatal(e)
		}
	}
	send(activity)
	if m, e := subscribers("writer"); e != nil || m[remote].Inbox == "" || accepted != 1 {
		t.Fatal(m, e)
	}
	send(map[string]any{"type": "Undo", "actor": remote, "id": remote + "/undo/1", "object": activity})
	if m, e := subscribers("writer"); e != nil || len(m) != 0 {
		t.Fatal(m, e)
	}
	raw, _ := json.Marshal(activity)
	w := httptest.NewRecorder()
	InboxHandler(w, httptest.NewRequest("POST", local+"/inbox", bytes.NewReader(raw)))
	if w.Code != 401 {
		t.Fatal(w.Code)
	}
}
