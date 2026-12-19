package inbox

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"mu/internal/auth"
	"mu/internal/thread"
	"mu/service/sms"
)

func TestImportedHeldSMSCannotBlockDestinationSender(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	owner, number := "imported-held-owner", "+447700900123"
	auth.SetAccountForTest(&auth.Account{ID: owner, Approved: true})
	defer auth.RemoveAccountForTest(owner)
	session, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	plan, err := thread.PreparePrivateRestore(owner, []thread.ExportThread{{
		Thread:   thread.Thread{ID: "imported-sms", Account: "source", Client: thread.SMSClient, Key: number, Started: now, Updated: now, Held: true},
		Messages: []thread.Message{{ID: "imported-sms-message", Thread: "imported-sms", Account: "source", Role: thread.RolePerson, Text: "Old message", At: now}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := thread.RestorePrivate(plan); err != nil {
		t.Fatal(err)
	}
	if got := thread.Get(owner, "imported-sms"); got == nil || got.Held {
		t.Fatalf("restored SMS retained live held state: %#v", got)
	}
	if got := Bridge(owner); len(got) != 0 {
		t.Fatalf("imported SMS exposed as routable IMAP mail: %#v", got)
	}

	values := url.Values{"id": {"imported-sms"}, "do": {"block"}}
	r := httptest.NewRequest(http.MethodPost, "/inbox/held", strings.NewReader(values.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.AddCookie(&http.Cookie{Name: "session", Value: session.Token})
	r.Header.Set("X-CSRF-Token", auth.CSRFToken(r))
	w := httptest.NewRecorder()
	HeldHandler(w, r)
	if w.Code != http.StatusNotFound {
		t.Fatalf("imported held action status = %d", w.Code)
	}
	if sms.OptedOut(number) {
		t.Fatal("imported SMS changed the destination suppression list")
	}
}
