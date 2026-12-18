package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"mu/internal/auth"
	"mu/internal/thread"
)

func TestInboxEventDraftIsOwnerScoped(t *testing.T) {
	const owner, other = "event-page-owner", "event-page-other"
	for _, id := range []string{owner, other} {
		auth.SetAccountForTest(&auth.Account{ID: id})
		defer auth.RemoveAccountForTest(id)
	}
	conversation := thread.Open(owner, "mail", "event-page-thread")
	thread.Name(owner, conversation.ID, `School trip <packing>`)
	defer thread.Forget(owner)

	do := func(account string) *httptest.ResponseRecorder {
		session, err := auth.CreateSession(account)
		if err != nil {
			t.Fatal(err)
		}
		defer auth.EndSession(session.Token)
		r := httptest.NewRequest(http.MethodGet, "/events?new=1&source="+conversation.ID, nil)
		r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
		w := httptest.NewRecorder()
		eventsPageHandler(w, r)
		return w
	}

	owned := do(owner)
	if owned.Code != http.StatusOK || !strings.Contains(owned.Body.String(), `value="School trip &lt;packing&gt;"`) ||
		!strings.Contains(owned.Body.String(), `href="/inbox?id=`+conversation.ID+`"`) {
		t.Fatalf("owned handoff = %d: %s", owned.Code, owned.Body.String())
	}
	foreign := do(other)
	if foreign.Code != http.StatusNotFound || strings.Contains(foreign.Body.String(), "School trip") {
		t.Fatalf("foreign handoff = %d and leaked source: %s", foreign.Code, foreign.Body.String())
	}
}
