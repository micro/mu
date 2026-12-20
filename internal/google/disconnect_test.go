package google

import (
	"errors"
	"testing"
	"time"
)

func TestDisconnectScopeSurvivesIncrementalConsent(t *testing.T) {
	const owner = "google_scope_disconnect_test"
	const other = "google_scope_disconnect_other"
	scopes := []string{ContactsScope, GmailScope, CalendarScope, DriveScope}
	Store(owner, "owner@example.test", "test-token", scopes)
	Store(other, "other@example.test", "other-token", scopes)
	t.Cleanup(func() {
		// No external revoke for fixture-only credentials.
		mu.Lock()
		delete(conns, owner)
		delete(conns, other)
		delete(access, owner)
		delete(access, other)
		_ = save()
		mu.Unlock()
	})
	if err := SetCalendarReminders(owner, true); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	access[owner] = cachedToken{token: "cached", expires: time.Now().Add(time.Hour)}
	mu.Unlock()
	if err := DisconnectScope(owner, ContactsScope); err != nil {
		t.Fatal(err)
	}
	if HasScope(owner, ContactsScope) || !HasScope(owner, GmailScope) || !HasScope(owner, CalendarScope) || !HasScope(owner, DriveScope) || !HasScope(other, ContactsScope) {
		t.Fatal("disconnect affected the wrong owner or scope")
	}
	if !ScopeDisabled(owner, ContactsScope) || len(Grants(owner)) != 3 {
		t.Fatal("account inventory did not reflect disconnect")
	}
	if _, err := accessToken(owner, ContactsScope); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("disabled scope reached token refresh: %v", err)
	}
	if !CalendarReminders(owner) {
		t.Fatal("contacts disconnect disabled calendar reminders")
	}
	// Reload disk state to verify opt-out survives a restart.
	mu.Lock()
	delete(conns, owner)
	mu.Unlock()
	Load()
	if !ScopeDisabled(owner, ContactsScope) {
		t.Fatal("disconnect did not persist")
	}
	// Google incremental consent may return all previously authorised scopes.
	StoreGrant(owner, "owner@example.test", "new-token", scopes, DriveScope)
	if HasScope(owner, ContactsScope) || !HasScope(owner, DriveScope) {
		t.Fatal("unrelated consent silently re-enabled disconnected service")
	}
	StoreGrant(owner, "owner@example.test", "new-token", scopes, ContactsScope)
	if !HasScope(owner, ContactsScope) || ScopeDisabled(owner, ContactsScope) {
		t.Fatal("explicit reconnect did not restore contacts")
	}
	if err := DisconnectScope(owner, CalendarScope); err != nil {
		t.Fatal(err)
	}
	if CalendarReminders(owner) || HasScope(owner, CalendarScope) {
		t.Fatal("disabled calendar remained accessible")
	}
	// A fresh grant after a removed/expired credential must not enable
	// additional services simply because Google includes old project scopes.
	mu.Lock()
	delete(conns, owner)
	mu.Unlock()
	StoreGrant(owner, "owner@example.test", "new-token", scopes, GmailScope)
	if !HasScope(owner, GmailScope) || HasScope(owner, ContactsScope) || HasScope(owner, CalendarScope) {
		t.Fatal("fresh consent activated services not requested in Micro")
	}
}
